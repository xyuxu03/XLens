// Package scheduler drives scans: stage dependency fan-in, batch slicing,
// feedback loops and the lifecycle (pause/resume/cancel/retry/append_stage).
// It is the control-plane state machine; it never executes jobs itself.
package scheduler

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/xyuxu/xlens/internal/scanner/cancel"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/queue"
)

// Defaults.
const (
	DefaultEvaluateInterval = 1 * time.Second
	DefaultBatchSize        = 100
)

// Event types appended to the scan event log.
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
	EvStageAppended  = "stage_appended"
	EvJobsEnqueued   = "jobs_enqueued"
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
	store model.Store
	q     *queue.Queue
	cfg   Config
	log   *slog.Logger
	now   func() time.Time
	newID func() string
	// cancelReg interrupts in-flight job contexts (pause_graceful / cancel).
	cancelReg *cancel.Registry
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

// WithCancels injects the shared job-cancel registry (used by the worker pool).
func (s *Scheduler) WithCancels(r *cancel.Registry) *Scheduler { s.cancelReg = r; return s }

// Run evaluates active scans until ctx is done. Returns ctx.Err().
func (s *Scheduler) Run(ctx context.Context) error {
	for {
		if err := s.tick(ctx); err != nil {
			s.log.Warn("scheduler tick", "err", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(s.cfg.PollInterval):
		}
	}
}

// WakeScan triggers immediate evaluation of one scan (used after append_stage,
// resume, retry, or throttled finding events).
func (s *Scheduler) WakeScan(ctx context.Context, scanID string) error {
	return s.evaluateScan(ctx, scanID)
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
