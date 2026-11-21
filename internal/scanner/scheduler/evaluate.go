package scheduler

import (
	"bytes"
	"context"
	"encoding/json"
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
		return s.driveRunning(ctx, sc, stages)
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
	return s.driveRunning(ctx, sc, stages)
}

// driveRunning unlocks ready stages, materializes their jobs, settles finished
// stages and then settles the scan. It loops until a fixed point because
// settling one stage can unlock the next.
func (s *Scheduler) driveRunning(ctx context.Context, sc *model.Scan, stages []*model.Stage) error {
	if sc.ExecutionMode == model.ExecutionRecipe {
		return s.driveRecipe(ctx, sc, stages)
	}
	const maxPasses = 64
	for pass := 0; pass < maxPasses; pass++ {
		changed := false
		stages, err := s.store.ListStages(ctx, sc.ID)
		if err != nil {
			return err
		}
		byName := map[string]*model.Stage{}
		for _, st := range stages {
			byName[st.Name] = st
		}
		// 1. Unlock and materialize pending stages whose deps are settled.
		for _, st := range stages {
			if st.Status != model.StagePending || !depsSettled(st, byName) {
				continue
			}
			if depsFailed(st, byName) {
				if err := s.cancelStage(ctx, st, "dependency failed"); err != nil {
					return err
				}
				changed = true
				continue
			}
			// Auto-skip optional stages whose capability has no executor
			// wired (e.g. fuzz when adapters.fuzz.enabled=false): mark done so the
			// scan proceeds instead of hanging on a stage no worker leases.
			if !s.capAvailable(st.Capability) {
				status, eventType := model.StageFailed, EvStageFailed
				if st.Optional {
					status, eventType = model.StageDone, EvStageDone
				}
				if err := s.store.UpdateStageStatus(ctx, st.ID, status, "capability not available"); err != nil {
					return err
				}
				_ = s.event(ctx, sc.ID, eventType, map[string]any{"stage": st.Name, "capability": st.Capability, "skipped": "no executor"})
				changed = true
				continue
			}
			if err := s.materializeStage(ctx, sc, st, stages); err != nil {
				return err
			}
			changed = true
		}
		// 2. Settle running stages whose deps are settled and have no active jobs.
		stages, err = s.store.ListStages(ctx, sc.ID)
		if err != nil {
			return err
		}
		byName = map[string]*model.Stage{}
		for _, st := range stages {
			byName[st.Name] = st
		}
		for _, st := range stages {
			if st.Status != model.StageRunning || !depsSettled(st, byName) {
				continue
			}
			counts, err := s.store.CountJobsByStage(ctx, st.ID)
			if err != nil {
				return err
			}
			if err := s.store.UpdateStageProgress(ctx, st.ID, counts.Total, counts.Done, counts.Failed, s.stageFindings(st)); err != nil {
				return err
			}
			if counts.Active() > 0 {
				continue
			}
			status, errMsg, typ := model.StageDone, "", EvStageDone
			if counts.Dead > 0 {
				status, errMsg, typ = model.StageFailed, "one or more jobs exhausted leases", EvStageFailed
			} else if counts.Failed > 0 && counts.Done == 0 {
				status, errMsg, typ = model.StageFailed, "all jobs failed", EvStageFailed
			}
			if err := s.store.UpdateStageStatus(ctx, st.ID, status, errMsg); err != nil {
				return err
			}
			_ = s.event(ctx, sc.ID, typ, map[string]any{"stage": st.Name})
			changed = true
		}
		// 3. Feedback re-opens: settled stages with new records on a feedback
		// edge (e.g. certificate SANs → DNS re-resolve) run another round.
		fbChanged, err := s.checkFeedback(ctx, sc, stages)
		if err != nil {
			return err
		}
		if fbChanged {
			changed = true
		}
		if !changed {
			break
		}
	}
	return s.settleScan(ctx, sc)
}

// checkFeedback re-opens a settled stage when a feedback edge has new upstream
// records and the feedback budget (rounds / jobs) is not exhausted. The
// re-opened stage is set back to pending; the regular materialization pass
// then consumes only the unconsumed records (cursor-based), so feedback rounds
// are incremental and restart-safe.
func (s *Scheduler) checkFeedback(ctx context.Context, sc *model.Scan, stages []*model.Stage) (bool, error) {
	byName := map[string]*model.Stage{}
	for _, st := range stages {
		byName[st.Name] = st
	}
	for _, st := range stages {
		if st.Status != model.StageDone || st.Feedback == nil || !st.Feedback.Enabled {
			continue
		}
		if st.Feedback.MaxRounds > 0 && st.Round >= st.Feedback.MaxRounds {
			continue
		}
		if st.Feedback.Budget > 0 && st.BudgetUsed >= st.Feedback.Budget {
			continue
		}
		for _, edge := range st.Inputs {
			if !edge.Feedback {
				continue
			}
			src, ok := byName[edge.From]
			if !ok || src.Status != model.StageDone {
				continue
			}
			key := materializeCursorKey(edge.From)
			lastSeq, err := s.store.GetStageCursor(ctx, st.ID, key)
			if err != nil {
				return false, err
			}
			records, newSeq, err := s.readSource(ctx, sc, edge.From, lastSeq, byName)
			if err != nil {
				return false, err
			}
			if len(records) == 0 {
				continue
			}
			// Net-new check (ADR 0009 修订二 known-limitation fix): raw records
			// that convert to zero inputs (e.g. non-TLS probes filtered out)
			// must not burn a feedback round. Advance the cursor past them so
			// the batch is never re-evaluated.
			converted, err := convertRecords(edge.Convert, records)
			if err != nil {
				return false, err
			}
			if len(converted) == 0 {
				if err := s.store.SetStageCursor(ctx, st.ID, key, newSeq); err != nil {
					return false, err
				}
				continue
			}
			converted, err = s.unseenStageInputs(ctx, st.ID, converted)
			if err != nil {
				return false, err
			}
			if len(converted) == 0 {
				if err := s.store.SetStageCursor(ctx, st.ID, key, newSeq); err != nil {
					return false, err
				}
				continue
			}
			if err := s.store.UpdateStageStatus(ctx, st.ID, model.StagePending, "feedback"); err != nil {
				return false, err
			}
			if err := s.store.UpdateStageFeedback(ctx, st.ID, st.Round+1, st.BudgetUsed); err != nil {
				return false, err
			}
			if err := s.reopenDoneDescendants(ctx, stages, st.Name); err != nil {
				return false, err
			}
			_ = s.event(ctx, sc.ID, EvStageFeedback, map[string]any{
				"stage":   st.Name,
				"round":   st.Round + 1,
				"records": len(records),
			})
			s.log.Debug("feedback round", "scan", sc.ID, "stage", st.Name, "round", st.Round+1, "records", len(records))
			return true, nil
		}
	}
	return false, nil
}

// unseenStageInputs filters records already materialized by this stage. The
// durable job inputs, rather than process memory, provide restart-safe feedback
// deduplication (for example a certificate repeating the same SAN every round).
func (s *Scheduler) unseenStageInputs(ctx context.Context, stageID string, records []json.RawMessage) ([]json.RawMessage, error) {
	jobs, err := s.store.ListJobsByStage(ctx, stageID)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]struct{})
	for _, job := range jobs {
		var inputs []json.RawMessage
		if err := json.Unmarshal(job.Inputs, &inputs); err != nil {
			return nil, err
		}
		for _, input := range inputs {
			var compact bytes.Buffer
			if err := json.Compact(&compact, input); err != nil {
				return nil, err
			}
			seen[compact.String()] = struct{}{}
		}
	}
	out := make([]json.RawMessage, 0, len(records))
	for _, record := range records {
		var compact bytes.Buffer
		if err := json.Compact(&compact, record); err != nil {
			return nil, err
		}
		if _, exists := seen[compact.String()]; !exists {
			out = append(out, record)
		}
	}
	return out, nil
}

// reopenDoneDescendants propagates a feedback generation through ordinary
// input edges. Existing cursors are retained, so each downstream stage consumes
// only newly produced records instead of replaying the entire scan.
func (s *Scheduler) reopenDoneDescendants(ctx context.Context, stages []*model.Stage, root string) error {
	affected := map[string]bool{root: true}
	changed := true
	for changed {
		changed = false
		for _, candidate := range stages {
			if affected[candidate.Name] || candidate.Status != model.StageDone {
				continue
			}
			for _, edge := range candidate.Inputs {
				if affected[edge.From] {
					if err := s.store.UpdateStageStatus(ctx, candidate.ID, model.StagePending, "upstream feedback"); err != nil {
						return err
					}
					affected[candidate.Name] = true
					changed = true
					break
				}
			}
		}
	}
	return nil
}

// settleScan finalizes the scan when all stages are terminal.
func (s *Scheduler) settleScan(ctx context.Context, sc *model.Scan) error {
	stages, err := s.store.ListStages(ctx, sc.ID)
	if err != nil {
		return err
	}
	allTerminal, anyFailed, anyDone := true, false, false
	for _, st := range stages {
		if !st.Status.Terminal() {
			allTerminal = false
		}
		if st.Status == model.StageFailed {
			anyFailed = true
		}
		if st.Status == model.StageDone {
			anyDone = true
		}
	}
	if !allTerminal {
		return s.reportProgress(ctx, sc.ID)
	}
	status := model.ScanCompleted
	errMsg := ""
	if anyFailed && !anyDone {
		status = model.ScanFailed
		errMsg = "one or more stages failed"
	}
	// Compute the final progress snapshot before settling, then finalize
	// scan status + target set state + progress in one atomic transaction.
	// The old code did these as three independent writes: a transient DB
	// error between them left the scan terminal (so ListActiveScans no
	// longer returned it) but target/progress stale and the completion
	// event missing, with no recovery path (XL-P1 finding).
	progress, err := s.finalProgress(ctx, sc.ID)
	if err != nil {
		return err
	}
	settled, finalProgress, err := s.store.SettleScan(ctx, sc.ID, sc.TargetSetID, model.ScanRunning, status, errMsg, progress)
	if err != nil {
		return err
	}
	if !settled {
		// Another pass already settled this scan; nothing more to do.
		return nil
	}
	finalScan, err := s.store.GetScan(ctx, sc.ID)
	if err != nil {
		return err
	}
	_ = finalScan.Progress // finalProgress is the authoritative snapshot
	_ = s.event(ctx, sc.ID, EvScanCompleted, map[string]any{
		"status":   string(status),
		"findings": finalProgress.Findings,
		"done":     finalProgress.Done,
		"failed":   finalProgress.Failed,
		"dead":     finalProgress.Dead,
		"total":    finalProgress.TotalJobs,
	})
	if status == model.ScanFailed {
		_ = s.event(ctx, sc.ID, EvScanFailed, map[string]any{"error": errMsg})
	}
	s.fireComplete(sc.ID, status)
	return nil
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
	return s.event(ctx, sc.ID, EvScanPaused, nil)
}

// finishCancelling waits for in-flight jobs to settle after cancellation.
func (s *Scheduler) finishCancelling(ctx context.Context, sc *model.Scan, stages []*model.Stage) error {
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
			if err := s.store.UpdateStageStatus(ctx, st.ID, model.StageCancelled, "scan cancelled"); err != nil {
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
	updated, err := s.store.UpdateScanStatusIfCurrent(ctx, sc.ID, model.ScanCancelling, model.ScanCancelled, "")
	if err != nil || !updated {
		return err
	}
	return s.event(ctx, sc.ID, EvScanCancelled, nil)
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
