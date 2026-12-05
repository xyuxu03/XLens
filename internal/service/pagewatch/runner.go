package pagewatch

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service/scan"
)

// PageWatchPipeline is the fixed built-in pipeline every watch runs through
// scan.ScanService. There is deliberately no second HTTP/job execution path.
const PageWatchPipeline = "page_watch"

// Default runner tunables. A failed watch backs off exponentially instead of
// tight-looping every tick; a stuck claim (process death between claim and
// scan attach) is retried after the claim timeout.
const (
	DefaultTickInterval = 30 * time.Second
	DefaultBackoffBase  = 5 * time.Minute
	DefaultBackoffMax   = 24 * time.Hour
	DefaultClaimTimeout = 10 * time.Minute
	DefaultDueLimit     = 200
	// DefaultSettlePageSize is the keyset page size the settle pass walks
	// active runs with. It bounds per-query work only — the pass always
	// pages to exhaustion, so how many runs get settled never depends on it.
	DefaultSettlePageSize = 200
)

// ScanAPI is the subset of scan.ScanService the runner drives. Injected as
// an interface so the runner never imports a second execution path — it
// always creates scans through the normal service seam (scope, egress,
// auth, policy snapshots included).
type ScanAPI interface {
	Create(ctx context.Context, req scan.CreateScanRequest) (*scan.CreateScanResult, error)
	// Get returns the scan detail (status + error) by full id or public seq.
	Get(ctx context.Context, idOrSeq string) (*scan.ScanDetail, error)
}

// WatchOps is the automation-state surface the runner needs. *Service
// implements it; tests fake it.
type WatchOps interface {
	ListDueRuns(ctx context.Context, until time.Time, limit int) ([]*Watch, error)
	ClaimRun(ctx context.Context, id, claimRef string, now time.Time) (bool, error)
	AttachRun(ctx context.Context, id, claimRef, scanID string, now time.Time) (bool, error)
	// ListActiveRunsPage returns the next keyset page of runs still attached
	// to a claim/scan, ordered by ascending watch id after afterID ("" starts
	// the pass). The settle pass pages to exhaustion — a fixed window would
	// let long-running watches rotate out of it and never settle.
	ListActiveRunsPage(ctx context.Context, afterID string, limit int) ([]*Watch, error)
	WatchByActiveScan(ctx context.Context, scanID string) (*Watch, error)
	CompleteRun(ctx context.Context, id, activeRef, errMsg string, nextRun *time.Time, now time.Time) (bool, error)
}

// Runner advances due watches: every tick it settles finished scans
// (success re-arms the schedule, failure writes last_error and backs off)
// and then fires due watches as normal page_watch scans. Stateless between
// ticks — all coordination state lives on the watch row (active_scan_id +
// next_run_at), so restarts and concurrent runner instances are safe.
type Runner struct {
	runs         WatchOps
	scans        ScanAPI
	log          *slog.Logger
	now          func() time.Time
	tickInterval time.Duration
	backoffBase  time.Duration
	backoffMax   time.Duration
	claimTimeout time.Duration
	dueLimit     int
	// settlePageSize bounds one ListActiveRunsPage query; the settle pass
	// itself pages to exhaustion (settleActive).
	settlePageSize int
}

func NewRunner(runs WatchOps, scans ScanAPI, log *slog.Logger) *Runner {
	if log == nil {
		log = slog.Default()
	}
	return &Runner{
		runs:           runs,
		scans:          scans,
		log:            log,
		now:            func() time.Time { return time.Now().UTC() },
		tickInterval:   DefaultTickInterval,
		backoffBase:    DefaultBackoffBase,
		backoffMax:     DefaultBackoffMax,
		claimTimeout:   DefaultClaimTimeout,
		dueLimit:       DefaultDueLimit,
		settlePageSize: DefaultSettlePageSize,
	}
}

// WithSettlePageSize overrides the settle pass's keyset page size (tests).
func (r *Runner) WithSettlePageSize(n int) *Runner {
	if n > 0 {
		r.settlePageSize = n
	}
	return r
}

// WithClock overrides the clock (tests).
func (r *Runner) WithClock(now func() time.Time) *Runner {
	if now != nil {
		r.now = now
	}
	return r
}

// WithBackoff overrides the failure backoff bounds (tests).
func (r *Runner) WithBackoff(base, max time.Duration) *Runner {
	if base > 0 {
		r.backoffBase = base
	}
	if max > 0 && max >= base {
		r.backoffMax = max
	}
	return r
}

// WithClaimTimeout overrides the stuck-claim timeout (tests).
func (r *Runner) WithClaimTimeout(d time.Duration) *Runner {
	if d > 0 {
		r.claimTimeout = d
	}
	return r
}

// Run is the resident loop: an immediate first tick (so a restart picks up
// due watches and leftover state without waiting a full interval), then a
// fixed 30s ticker. The caller owns the context (cmd orchestration.Background).
func (r *Runner) Run(ctx context.Context) {
	defer func() {
		if rec := recover(); rec != nil {
			r.log.Error("page watch runner panic", "panic", rec, "stack", string(debug.Stack()))
		}
	}()
	r.Tick(ctx)
	t := time.NewTicker(r.tickInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			r.Tick(ctx)
		}
	}
}

// Tick runs one scheduler pass synchronously: settle attached scans first
// (finished runs release their claim and schedule the next), then claim and
// fire due watches. Safe to call concurrently — every transition is guarded
// by the watch row.
func (r *Runner) Tick(ctx context.Context) {
	if err := r.settleActive(ctx); err != nil {
		r.log.Warn("page watch settle failed", "err", err)
	}
	if err := r.fireDue(ctx); err != nil {
		r.log.Warn("page watch fire failed", "err", err)
	}
}

// SettleScan settles the watch bound to one completed scan. Wired to the
// scheduler's onScanComplete hook so a finished run releases its claim
// immediately instead of waiting for the next tick. Watches not bound to a
// scan are a no-op (the hook fires for every scan, not just watch scans).
func (r *Runner) SettleScan(ctx context.Context, scanID string) error {
	w, err := r.runs.WatchByActiveScan(ctx, scanID)
	if err != nil {
		if errors.Is(err, ErrWatchNotFound) {
			return nil
		}
		return err
	}
	r.settleWatch(ctx, w)
	return nil
}

// settleActive walks EVERY active run through keyset pages (id ascending):
// each pass examines each attached claim/scan exactly once, no matter how
// many exist — a fixed single page would let long-running watches (whose
// updated_at stops moving) rotate out of the window and never settle, wedging
// their claims forever even after their scans finished.
func (r *Runner) settleActive(ctx context.Context) error {
	afterID := ""
	for {
		watches, err := r.runs.ListActiveRunsPage(ctx, afterID, r.settlePageSize)
		if err != nil {
			return err
		}
		for _, w := range watches {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			r.settleWatch(ctx, w)
		}
		if len(watches) < r.settlePageSize {
			return nil
		}
		afterID = watches[len(watches)-1].ID
	}
}

// settleWatch releases one active claim when its run is finished:
//   - a claim token older than the claim timeout means the process died
//     between claim and scan attach — release with an error and back off;
//   - an attached terminal scan releases with success (next scheduled run)
//     or failure (last_error + backoff);
//   - a still-running scan keeps its claim — it must never be re-fired.
func (r *Runner) settleWatch(ctx context.Context, w *Watch) {
	now := r.now()
	ref := w.ActiveScanID
	if ref == "" {
		return
	}
	if strings.HasPrefix(ref, ClaimPrefix) {
		if w.LastAttemptAt == nil || now.Sub(*w.LastAttemptAt) <= r.claimTimeout {
			return // scan creation in flight
		}
		if ok, err := r.runs.CompleteRun(ctx, w.ID, ref, "page watch scan creation did not complete", r.backoffNext(w, now), now); err != nil {
			r.log.Warn("page watch claim release failed", "watch", w.ID, "err", err)
		} else if ok {
			r.log.Warn("page watch claim released", "watch", w.ID, "url", w.URL)
		}
		return
	}
	detail, err := r.scans.Get(ctx, ref)
	if err != nil {
		if model.IsNotFound(err) {
			// The watch's scan was deleted. Terminal scans are deletable and
			// the completion hook only fires for completed scans, so this is
			// a normal outcome (delete raced the settle pass, or a failed
			// scan was cleaned up before the next tick). Holding the claim
			// forever would silently stop the watch: settle it as a failed
			// run — last_error + failure backoff — so the schedule re-arms.
			r.complete(ctx, w, ref, "page watch scan no longer exists (deleted)", now)
			return
		}
		r.log.Warn("page watch scan lookup failed", "watch", w.ID, "scan", ref, "err", err)
		return
	}
	sc := detail.Scan
	switch sc.Status {
	case model.ScanCompleted:
		r.complete(ctx, w, ref, "", now)
	case model.ScanFailed, model.ScanCancelled:
		msg := "page watch scan failed"
		if sc.Status == model.ScanCancelled {
			msg = "page watch scan cancelled"
		}
		if sc.Error != "" {
			msg += ": " + sc.Error
		}
		r.complete(ctx, w, ref, msg, now)
	default:
		// running / pausing / paused / cancelling — leave the claim.
	}
}

// complete releases the claim and schedules the next run. errMsg empty is
// success: the schedule re-arms. Otherwise the failure streak increments and
// the next run backs off exponentially.
func (r *Runner) complete(ctx context.Context, w *Watch, ref, errMsg string, now time.Time) {
	msg := truncateError(errMsg)
	var next *time.Time
	interval := time.Duration(w.IntervalSeconds) * time.Second
	switch {
	case !w.Enabled:
		next = nil // disabled mid-run: stay idle until re-enabled
	case msg == "":
		n, nerr := NextScheduledRun(interval, w.Cron, now)
		if nerr != nil {
			msg = truncateError(nerr.Error())
			next = r.backoffNext(w, now)
		} else {
			next = n
		}
	default:
		next = r.backoffNext(w, now)
	}
	ok, err := r.runs.CompleteRun(ctx, w.ID, ref, msg, next, now)
	if err != nil {
		r.log.Warn("page watch complete failed", "watch", w.ID, "err", err)
		return
	}
	if !ok {
		// The watch row moved on (deleted, or completed elsewhere) — nothing to do.
		return
	}
	if msg == "" {
		r.log.Info("page watch run completed", "watch", w.ID, "url", w.URL)
	} else {
		r.log.Warn("page watch run failed", "watch", w.ID, "url", w.URL, "err", msg)
	}
}

// backoffNext computes the exponential failure backoff: base * 2^failures
// capped at max. failures counts the run being completed, so the first
// failure waits one base interval, the second twice that, and so on — never
// a 30s tight loop.
func (r *Runner) backoffNext(w *Watch, now time.Time) *time.Time {
	failures := w.ConsecutiveFailures + 1
	delay := r.backoffBase
	for i := 1; i < failures && delay < r.backoffMax; i++ {
		delay *= 2
	}
	if delay > r.backoffMax || delay <= 0 {
		delay = r.backoffMax
	}
	n := now.Add(delay)
	return &n
}

func (r *Runner) fireDue(ctx context.Context) error {
	now := r.now()
	due, err := r.runs.ListDueRuns(ctx, now, r.dueLimit)
	if err != nil {
		return err
	}
	for _, w := range due {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		r.fireOne(ctx, w, now)
	}
	return nil
}

// fireOne claims one due watch and starts its scan. The claim (not the list
// read) is the gate: a watch claimed by another tick, an earlier pass or
// another process is skipped here without side effects.
func (r *Runner) fireOne(ctx context.Context, w *Watch, now time.Time) {
	claimRef := ClaimPrefix + uuid.NewString()
	claimed, err := r.runs.ClaimRun(ctx, w.ID, claimRef, now)
	if err != nil {
		r.log.Warn("page watch claim failed", "watch", w.ID, "err", err)
		return
	}
	if !claimed {
		return
	}
	res, err := r.scans.Create(ctx, scan.CreateScanRequest{
		ProjectID: w.ProjectID,
		Name:      "page watch: " + w.URL,
		Targets:   []string{w.URL},
		Pipeline:  PageWatchPipeline,
	})
	if err == nil && res != nil && res.Scan != nil && len(res.Skipped) == 0 {
		scanID := res.Scan.ID
		attached, aerr := r.runs.AttachRun(ctx, w.ID, claimRef, scanID, now)
		if aerr != nil {
			r.log.Warn("page watch attach failed", "watch", w.ID, "scan", scanID, "err", aerr)
			return
		}
		if !attached {
			// Watch deleted or completed elsewhere during creation; the
			// scan still runs normally — it is a plain scan, just
			// untracked by the (gone) watch row.
			r.log.Warn("page watch attach missed", "watch", w.ID, "scan", scanID)
			return
		}
		r.log.Info("page watch scan created", "watch", w.ID, "url", w.URL, "scan", scanID)
		return
	}
	// Creation failed, bounced off the confirmation budget, or every target
	// was skipped (e.g. the watch URL left the project scope). The claim is
	// released with a visible error and the failure backoff.
	msg := creationFailure(res, err)
	r.log.Warn("page watch scan create failed", "watch", w.ID, "url", w.URL, "err", msg)
	if ok, cerr := r.runs.CompleteRun(ctx, w.ID, claimRef, truncateError(msg), r.backoffNext(w, now), now); cerr != nil {
		r.log.Warn("page watch cleanup failed", "watch", w.ID, "err", cerr)
	} else if !ok {
		r.log.Warn("page watch cleanup missed", "watch", w.ID)
	}
}

// creationFailure renders a scan-creation outcome as one visible error.
func creationFailure(res *scan.CreateScanResult, err error) string {
	if err != nil {
		return err.Error()
	}
	if res == nil {
		return "scan creation returned no result"
	}
	if res.RequiresConfirmation {
		return "watch scan creation requires confirmation"
	}
	if len(res.Skipped) > 0 {
		reasons := make([]string, 0, len(res.Skipped))
		for i, sk := range res.Skipped {
			if i >= 3 {
				break
			}
			reasons = append(reasons, sk.Raw+": "+sk.Reason)
		}
		if len(res.Skipped) > 3 {
			reasons = append(reasons, fmt.Sprintf("(+%d more)", len(res.Skipped)-3))
		}
		return "watch URL rejected: " + strings.Join(reasons, "; ")
	}
	if res.Scan == nil {
		return "scan creation returned no scan"
	}
	return "scan creation failed"
}

// truncateError bounds last_error so a giant driver message cannot bloat the
// watch row.
func truncateError(msg string) string {
	const maxRunes = 512
	runes := []rune(msg)
	if len(runes) <= maxRunes {
		return msg
	}
	return string(runes[:maxRunes]) + "…"
}
