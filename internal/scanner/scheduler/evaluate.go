package scheduler

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

// evaluateScan advances one scan's state machine by one pass. A database
// lease covers both Run ticks and lifecycle entry points, so materialization
// and settlement cannot interleave across schedulers or processes.
func (s *Scheduler) evaluateScan(ctx context.Context, scanID string) error {
	token := uuid.NewString()
	acquired, err := s.store.AcquireScheduler(ctx, scanID, "scheduler", token, 30*time.Second)
	if err != nil || !acquired {
		return err
	}
	defer func() { _ = s.store.ReleaseScheduler(context.Background(), scanID, token) }()
	return s.evaluateScanLocked(ctx, scanID)
}

func (s *Scheduler) evaluateScanLocked(ctx context.Context, scanID string) error {
	sc, err := s.store.GetScan(ctx, scanID)
	if err != nil {
		return err
	}
	stages, err := s.store.ListStages(ctx, scanID)
	if err != nil {
		return err
	}

	switch sc.Status {
	case model.ScanPending:
		return s.startScan(ctx, sc)
	case model.ScanRunning:
		return s.driveRecipe(ctx, sc, stages)
	case model.ScanPausing:
		return s.drainPausing(ctx, sc, stages)
	case model.ScanCancelling:
		return s.finishCancelling(ctx, sc, stages)
	default:
		return nil
	}
}

// startScan transitions a fresh scan to running.
func (s *Scheduler) startScan(ctx context.Context, sc *model.Scan) error {
	if err := s.store.UpdateTargetSetState(ctx, sc.TargetSetID, model.TargetStateExpanded); err != nil {
		return err
	}
	updated, err := s.store.UpdateScanStatusIfCurrent(ctx, sc.ID, model.ScanPending, model.ScanRunning, "")
	if err != nil || !updated {
		return err
	}
	_ = s.event(ctx, sc.ID, EvScanStarted, map[string]any{"pipeline": sc.Pipeline})
	stages, err := s.store.ListStages(ctx, sc.ID)
	if err != nil {
		return err
	}
	sc.Status = model.ScanRunning
	s.notifyScanChange(sc.ID)
	return s.driveRecipe(ctx, sc, stages)
}

// settleScan finalizes the scan when all stages are terminal.
func (s *Scheduler) settleScan(ctx context.Context, sc *model.Scan) error {
	stages, err := s.store.ListStages(ctx, sc.ID)
	if err != nil {
		return err
	}
	allTerminal, requiredFailed := true, false
	for _, st := range stages {
		if !st.Status.Terminal() {
			allTerminal = false
		}
		if stageRequired(st) && statusIsFailure(st.Status) {
			requiredFailed = true
		}
	}
	if !allTerminal {
		return s.reportProgress(ctx, sc.ID)
	}
	status := model.ScanCompleted
	errMsg := ""
	if requiredFailed {
		status = model.ScanFailed
		errMsg = "one or more required stages failed or were cancelled"
	}
	// Compute the final progress snapshot before settling: the transition,
	// the target-set state and this snapshot commit in one transaction, and
	// (on the SettleScanWithEvents path) so does the terminal event — a
	// reader that sees the scan terminal necessarily sees its terminal event.
	progress, err := s.finalProgress(ctx, sc.ID)
	if err != nil {
		return err
	}
	// The terminal payload keeps the current final values of the run: the
	// final progress snapshot and the settled status/error.
	terminalPayload := map[string]any{
		"status":   string(status),
		"findings": progress.Findings,
		"done":     progress.Done,
		"failed":   progress.Failed,
		"dead":     progress.Dead,
		"total":    progress.TotalJobs,
	}
	eventType := EvScanCompleted
	if status == model.ScanFailed {
		terminalPayload["error"] = errMsg
		eventType = EvScanFailed
	}
	terminalEvent := &model.ScanEvent{
		ScanID: sc.ID, Type: eventType, Payload: terminalPayload, CreatedAt: s.now(),
	}

	settled := false
	// Same-commit settlement is the only path: the status CAS, target/
	// progress writes and the terminal event land in ONE transaction, so a
	// terminal scan without its terminal event is impossible. If the event
	// write fails the WHOLE settle rolls back and the next pass retries;
	// settled=false (another pass won) appends no event.
	settler, ok := s.store.(terminalEventSettler)
	if !ok {
		return fmt.Errorf("store does not support atomic settlement with terminal events")
	}
	settled, progress, err = settler.SettleScanWithEvents(ctx, sc.ID, sc.TargetSetID,
		model.ScanRunning, status, errMsg, progress, []*model.ScanEvent{terminalEvent})
	if err != nil {
		return err
	}
	if !settled {
		// Another pass already settled this scan; nothing more to do.
		return nil
	}
	if _, err := s.store.GetScan(ctx, sc.ID); err != nil {
		return err
	}
	s.notifyScanChange(sc.ID)
	// fireComplete still runs after the settlement (and its event) commit.
	s.fireComplete(sc.ID, status)
	return nil
}

// terminalEventSettler is the same-transaction settle path: the terminal
// transition and its terminal event(s) commit together. *storage.Store
// implements it; every store the scheduler runs against must.
type terminalEventSettler interface {
	SettleScanWithEvents(ctx context.Context, scanID, targetSetID string, expected, status model.ScanStatus, errMsg string, progress model.ScanProgress, events []*model.ScanEvent) (bool, model.ScanProgress, error)
}

// finalProgress computes the terminal progress snapshot for a scan from
// job counts and stage findings. It mirrors reportProgress but returns the
// value instead of writing it, so SettleScan can write it inside the
// settlement transaction.
func (s *Scheduler) finalProgress(ctx context.Context, scanID string) (model.ScanProgress, error) {
	counts, err := s.store.CountJobStatusByScan(ctx, scanID)
	if err != nil {
		return model.ScanProgress{}, err
	}
	stages, err := s.store.ListStages(ctx, scanID)
	if err != nil {
		return model.ScanProgress{}, err
	}
	findings := 0
	for _, st := range stages {
		findings += st.Findings
	}
	return model.ScanProgress{
		TotalJobs: counts.Total,
		Queued:    counts.Queued,
		Leased:    counts.Leased,
		Running:   counts.Running,
		Done:      counts.Done,
		Failed:    counts.Failed,
		Dead:      counts.Dead,
		Cancelled: counts.Cancelled,
		Findings:  findings,
	}, nil
}

// fireComplete runs the optional post-scan hook detached from the control
// loop. A panic in enrichment must never take the scheduler down.
func (s *Scheduler) fireComplete(scanID string, status model.ScanStatus) {
	if s.onScanComplete == nil || status != model.ScanCompleted {
		return
	}
	ctx := s.runCtx
	if ctx == nil {
		ctx = context.Background()
	}
	s.hooks.Add(1)
	go func() {
		defer s.hooks.Done()
		defer func() {
			if r := recover(); r != nil {
				s.log.Error("on_scan_complete panic", "panic", r, "scan", scanID)
			}
		}()
		s.onScanComplete(ctx, scanID)
	}()
}

// drainPausing waits for in-flight jobs to settle, then marks the scan paused.
func (s *Scheduler) drainPausing(ctx context.Context, sc *model.Scan, stages []*model.Stage) error {
	counts, err := s.store.CountJobStatusByScan(ctx, sc.ID)
	if err != nil {
		return err
	}
	if counts.Leased+counts.Running > 0 {
		// Still draining.
		return s.reportProgress(ctx, sc.ID)
	}
	// Queued jobs stay queued (they will not be leased while paused).
	updated, err := s.store.UpdateScanStatusIfCurrent(ctx, sc.ID, model.ScanPausing, model.ScanPaused, "")
	if err != nil || !updated {
		return err
	}
	if err := s.event(ctx, sc.ID, EvScanPaused, nil); err != nil {
		return err
	}
	s.notifyScanChange(sc.ID)
	return nil
}

// finishCancelling waits for in-flight jobs to settle after cancellation.
func (s *Scheduler) finishCancelling(ctx context.Context, sc *model.Scan, stages []*model.Stage) error {
	return s.finishCancellingWith(ctx, sc, stages, cancelFinalize{
		stageReason: "scan cancelled",
	})
}

// cancelFinalize carries the operator-visible strings of a cancellation
// convergence: the reason stamped on cancelled stage rows, the scan-level
// error (empty for a user-requested cancel), and the payload of the
// scan_cancelled event.
type cancelFinalize struct {
	stageReason  string
	scanError    string
	eventPayload map[string]any
}

// finishCancellingWith is finishCancelling with the settlement payload made
// explicit. It re-sweeps late-queued jobs, waits for all non-terminal jobs to
// drain, marks remaining stages cancelled and finalizes the scan.
func (s *Scheduler) finishCancellingWith(ctx context.Context, sc *model.Scan, stages []*model.Stage, fin cancelFinalize) error {
	if fin.stageReason == "" {
		fin.stageReason = "scan cancelled"
	}
	counts, err := s.store.CountJobStatusByScan(ctx, sc.ID)
	if err != nil {
		return err
	}
	if counts.Queued > 0 {
		// Late-queued jobs are a black hole without a re-sweep: the lease
		// filter excludes cancelling scans, so nothing will ever run them.
		// They appear when stage materialization (or an interrupted
		// worker's retry-requeue) lands after the cancel sweep raced past
		// it — without this the scan wedges in `cancelling` forever (and a
		// wedged scan 409-blocks project deletion). Re-sweep, then recount.
		if _, err := s.q.CancelScan(ctx, sc.ID); err != nil {
			return err
		}
		if counts, err = s.store.CountJobStatusByScan(ctx, sc.ID); err != nil {
			return err
		}
	}
	if counts.Leased+counts.Running+counts.Queued > 0 {
		return s.reportProgress(ctx, sc.ID)
	}
	for _, st := range stages {
		if !st.Status.Terminal() {
			if err := s.store.UpdateStageStatus(ctx, st.ID, model.StageCancelled, fin.stageReason); err != nil {
				return err
			}
		}
	}
	// Refresh the progress snapshot to the terminal state so /summary no
	// longer reports stale queued/running counts after a cancel (the old
	// snapshot stayed at the last running-state values, confusing operators
	// who saw "queued: 17" on a cancelled scan).
	if err := s.store.UpdateScanProgress(ctx, sc.ID, model.ScanProgress{
		TotalJobs: counts.Total,
		Done:      counts.Done,
		Failed:    counts.Failed,
		Dead:      counts.Dead,
		Cancelled: counts.Cancelled + counts.Queued + counts.Leased + counts.Running,
	}); err != nil {
		return err
	}
	updated, err := s.store.UpdateScanStatusIfCurrent(ctx, sc.ID, model.ScanCancelling, model.ScanCancelled, fin.scanError)
	if err != nil || !updated {
		return err
	}
	if err := s.event(ctx, sc.ID, EvScanCancelled, fin.eventPayload); err != nil {
		return err
	}
	s.notifyScanChange(sc.ID)
	return nil
}

// depsSettled reports whether every input dependency has reached a stable
// terminal watermark. Optional controls failure propagation, not readiness:
// starting a consumer before an optional producer finishes would silently
// discard all of that producer's later output.
func depsSettled(st *model.Stage, byName map[string]*model.Stage) bool {
	for _, d := range st.Deps {
		dep, ok := byName[d]
		if !ok {
			continue
		}
		if !dep.Status.Terminal() {
			return false
		}
	}
	return true
}

// depsFailed reports whether any dependency failed or was cancelled in a way
// that must cancel this stage. Optional deps (best-effort) and deps with
// on_failure=continue are tolerated: the dependent runs with whatever outputs
// exist (ADR 0010).
func depsFailed(st *model.Stage, byName map[string]*model.Stage) bool {
	for _, d := range st.Deps {
		dep, ok := byName[d]
		if !ok {
			continue
		}
		if dep.Status == model.StageFailed || dep.Status == model.StageCancelled {
			if depTolerated(dep) {
				continue
			}
			return true
		}
	}
	return false
}

// depTolerated reports whether a failed/cancelled dependency must not cancel
// the dependent stage.
func depTolerated(dep *model.Stage) bool {
	return dep.Optional || dep.OnFailure == "continue"
}

// stageRequired distinguishes a phase whose failure must fail the scan, i.e.
// neither optional nor explicitly on_failure=continue.
func stageRequired(st *model.Stage) bool {
	return st != nil && !st.Optional && st.OnFailure != "continue"
}

func statusIsFailure(status model.StageStatus) bool {
	return status == model.StageFailed || status == model.StageCancelled
}

func (s *Scheduler) cancelStage(ctx context.Context, st *model.Stage, reason string) error {
	if err := s.store.UpdateStageStatus(ctx, st.ID, model.StageCancelled, reason); err != nil {
		return err
	}
	return s.event(ctx, st.ScanID, EvStageCancelled, map[string]any{"stage": st.Name, "reason": reason})
}

// reportProgress recomputes scan progress from job counts.
func (s *Scheduler) reportProgress(ctx context.Context, scanID string) error {
	counts, err := s.store.CountJobStatusByScan(ctx, scanID)
	if err != nil {
		return err
	}
	stages, err := s.store.ListStages(ctx, scanID)
	if err != nil {
		return err
	}
	findings := 0
	for _, st := range stages {
		findings += st.Findings
	}
	return s.store.UpdateScanProgress(ctx, scanID, model.ScanProgress{
		TotalJobs: counts.Total,
		Queued:    counts.Queued,
		Leased:    counts.Leased,
		Running:   counts.Running,
		Done:      counts.Done,
		Failed:    counts.Failed,
		Dead:      counts.Dead,
		Cancelled: counts.Cancelled,
		Findings:  findings,
	})
}

func (s *Scheduler) event(ctx context.Context, scanID, typ string, payload map[string]any) error {
	if payload == nil {
		payload = map[string]any{}
	}
	_, err := s.store.AppendEvent(ctx, &model.ScanEvent{
		ScanID:    scanID,
		Type:      typ,
		Payload:   payload,
		CreatedAt: s.now(),
	})
	return err
}
