// Package scheduler drives scans: recipe phases in ordinal order, batch
// slicing and the lifecycle (pause/resume/cancel/retry). It is the
// control-plane state machine; it never executes jobs itself.
package scheduler

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/xyuxu/xlens/internal/scanner/cancel"
	"github.com/xyuxu/xlens/internal/scanner/count"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/queue"
)

// Defaults.
const (
	DefaultEvaluateInterval = 1 * time.Second
	DefaultBatchSize        = 100
)

// ---------------------------------------------------------------------------
// Event types appended to the scan event log.
// ---------------------------------------------------------------------------
const (
	EvScanStarted    = "scan_started"
	EvScanCompleted  = "scan_completed"
	EvScanFailed     = "scan_failed"
	EvScanCancelled  = "scan_cancelled"
	EvScanPaused     = "scan_paused"
	EvScanResumed    = "scan_resumed"
	EvStageStarted   = "stage_started"
	EvStageDone      = "stage_done"
	EvStageFailed    = "stage_failed"
	EvStageCancelled = "stage_cancelled"
	EvJobsEnqueued   = "jobs_enqueued"
	// EvAssetDiscovered is the domain event appended by the merger/emit
	// path when a finding is ingested (ADR 0009 discovery timeline).
	EvAssetDiscovered = "asset_discovered"
)

// Config configures a Scheduler.
type Config struct {
	// EvaluateInterval is the control-loop tick. Jobs are also drained on wake.
	EvaluateInterval time.Duration
	// PollInterval is the wait between two full passes when nothing changed.
	PollInterval time.Duration
	// PageSize bounds a single source read during materialization.
	PageSize int
}

// Scheduler coordinates scans against the store and queue.
type Scheduler struct {
	store    model.Store
	q        *queue.Queue
	cfg      Config
	log      *slog.Logger
	now      func() time.Time
	newID    func() string
	findings *count.StageFindings
	wake     atomic.Pointer[chan struct{}]
	// cancelReg interrupts in-flight job contexts (pause_graceful / cancel).
	cancelReg *cancel.Registry
	// availableCaps reports which capabilities have an executor wired (nil =
	// all capabilities available; non-nil = only the listed ones). Optional
	// stages whose capability is not in this set are auto-skipped at
	// materialization time so an unwired optional stage (e.g. fuzz when the
	// fuzzer is disabled) never hangs the scan.
	availableCaps map[string]struct{}
	// onScanComplete runs after a scan reaches completed. It is invoked in a
	// detached goroutine so enrichment (screenshots, notifications) cannot
	// stall the control loop.
	onScanComplete func(context.Context, string)
	// onScanChange is a fast post-commit notification (realtime hub) fired
	// after scan status transitions so subscribers converge immediately.
	onScanChange func(string)
	runCtx       context.Context
	hooks        sync.WaitGroup
}

// New builds a Scheduler.
func New(store model.Store, q *queue.Queue, cfg Config, log *slog.Logger) *Scheduler {
	if log == nil {
		log = slog.Default()
	}
	if cfg.EvaluateInterval <= 0 {
		cfg.EvaluateInterval = DefaultEvaluateInterval
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 200 * time.Millisecond
	}
	if cfg.PageSize <= 0 {
		cfg.PageSize = 1000
	}
	return &Scheduler{
		store:     store,
		q:         q,
		cfg:       cfg,
		log:       log,
		now:       time.Now,
		newID:     uuid.NewString,
		cancelReg: cancel.New(),
	}
}

// WithClock / WithIDs allow deterministic tests.
func (s *Scheduler) WithClock(f func() time.Time) *Scheduler { s.now = f; return s }
func (s *Scheduler) WithIDs(f func() string) *Scheduler      { s.newID = f; return s }

// WithOnScanComplete registers a best-effort post-scan enrichment hook
// (screenshots, notifications). It runs detached and must respect ctx.
func (s *Scheduler) WithOnScanComplete(f func(context.Context, string)) *Scheduler {
	s.onScanComplete = f
	return s
}

// WithOnScanChange registers a fast post-commit status-change hook (realtime
// hub notification). It runs synchronously and must not block.
func (s *Scheduler) WithOnScanChange(f func(string)) *Scheduler {
	s.onScanChange = f
	return s
}

func (s *Scheduler) notifyScanChange(scanID string) {
	if s.onScanChange != nil && scanID != "" {
		s.onScanChange(scanID)
	}
}

// WithCancels injects the shared job-cancel registry (used by the worker pool).
func (s *Scheduler) WithCancels(r *cancel.Registry) *Scheduler { s.cancelReg = r; return s }

// WithCapabilities injects the set of capabilities that have an executor
// wired (from the execs map). Optional stages whose capability is not in this
// set are auto-skipped at materialization so an unwired optional stage (e.g.
// fuzz when the in-process fuzzer is disabled) never hangs the scan. nil =
// all
// capabilities are available (backward-compatible with tests that don't set
// it; an injected empty set means no capability is available).
func (s *Scheduler) WithCapabilities(caps map[string]struct{}) *Scheduler {
	s.availableCaps = caps
	return s
}

// capAvailable reports whether a capability has an executor wired. When
// availableCaps is nil (not set, e.g. in unit tests), all capabilities are
// considered available.
func (s *Scheduler) capAvailable(capName string) bool {
	if s.availableCaps == nil {
		return true
	}
	_, ok := s.availableCaps[capName]
	return ok
}

// WithFindings injects the shared stage findings counter (bumped by the
// worker emit path); the scheduler folds it into Stage.Findings.
func (s *Scheduler) WithFindings(c *count.StageFindings) *Scheduler { s.findings = c; return s }

// stageFindings returns the effective findings count of a stage: the stored
// value, or the in-process counter when it is ahead (restarts keep the
// persisted value authoritative until new findings arrive).
func (s *Scheduler) stageFindings(st *model.Stage) int {
	n := st.Findings
	if c := s.findings.Get(st.ID); c > n {
		n = c
	}
	return n
}

// Run evaluates active scans until ctx is done. Returns ctx.Err().
func (s *Scheduler) Run(ctx context.Context) error {
	s.runCtx = ctx
	defer s.hooks.Wait()
	wake := make(chan struct{}, 1)
	s.wake.Store(&wake)
	defer s.wake.Store(nil)
	for {
		if err := s.tick(ctx); err != nil {
			s.log.Warn("scheduler tick", "err", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-wake:
		case <-time.After(s.cfg.PollInterval):
		}
	}
}

// WakeScan triggers immediate evaluation of one scan (used after scan creation,
// resume, retry, or throttled finding events). The wake is funneled through
// the single Run loop so evaluations never race (concurrent evaluate calls
// otherwise emit duplicate scan_started / stage_started events).
func (s *Scheduler) WakeScan(ctx context.Context, scanID string) error {
	if v := s.wake.Load(); v != nil {
		select {
		case *v <- struct{}{}:
		default:
		}
	}
	return nil
}

func (s *Scheduler) tick(ctx context.Context) error {
	scans, err := s.store.ListActiveScans(ctx)
	if err != nil {
		return err
	}
	for _, sc := range scans {
		if err := s.evaluateScan(ctx, sc.ID); err != nil {
			s.log.Warn("evaluate scan", "scan", sc.ID, "err", err)
		}
	}
	return nil
}
