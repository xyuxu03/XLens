package scheduler

import (
	"context"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

// evaluateScan advances one scan's state machine by one pass.
func (s *Scheduler) evaluateScan(ctx context.Context, scanID string) error {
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
	if err := s.store.UpdateScanStatus(ctx, sc.ID, model.ScanRunning, ""); err != nil {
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
			if err := s.store.UpdateStageProgress(ctx, st.ID, counts.Total, counts.Done, counts.Failed, st.Findings); err != nil {
				return err
			}
			if counts.Active() > 0 {
				continue
			}
			status, errMsg, typ := model.StageDone, "", EvStageDone
			if counts.Failed > 0 && counts.Done == 0 {
				status, errMsg, typ = model.StageFailed, "all jobs failed", EvStageFailed
			}
			if err := s.store.UpdateStageStatus(ctx, st.ID, status, errMsg); err != nil {
				return err
			}
			_ = s.event(ctx, sc.ID, typ, map[string]any{"stage": st.Name})
			changed = true
		}
		if !changed {
			break
		}
	}
	return s.settleScan(ctx, sc)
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
	if err := s.store.UpdateScanStatus(ctx, sc.ID, status, errMsg); err != nil {
		return err
	}
	_ = s.event(ctx, sc.ID, EvScanCompleted, map[string]any{"status": string(status)})
	if status == model.ScanFailed {
		_ = s.event(ctx, sc.ID, EvScanFailed, map[string]any{"error": errMsg})
	}
	return s.reportProgress(ctx, sc.ID)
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
	if err := s.store.UpdateScanStatus(ctx, sc.ID, model.ScanPaused, ""); err != nil {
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
	if err := s.store.UpdateScanStatus(ctx, sc.ID, model.ScanCancelled, ""); err != nil {
		return err
	}
	return s.event(ctx, sc.ID, EvScanCancelled, nil)
}

// depsSettled reports whether all dependencies are terminal.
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

// depsFailed reports whether any dependency failed or was cancelled.
func depsFailed(st *model.Stage, byName map[string]*model.Stage) bool {
	for _, d := range st.Deps {
		dep, ok := byName[d]
		if !ok {
			continue
		}
		if dep.Status == model.StageFailed || dep.Status == model.StageCancelled {
			return true
		}
	}
	return false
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
