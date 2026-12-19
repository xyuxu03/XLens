package scheduler

import (
	"context"
	"fmt"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

// PauseMode selects pause semantics (ADR 0005).
const (
	PauseDrain    = "drain"
	PauseGraceful = "graceful"
)

// Pause requests a pause. graceful=true additionally interrupts in-flight jobs
// (which are requeued with partial results kept); graceful=false drains.
func (s *Scheduler) Pause(ctx context.Context, scanID, mode string) error {
	sc, err := s.store.GetScan(ctx, scanID)
	if err != nil {
		return err
	}
	if sc.Status != model.ScanRunning && sc.Status != model.ScanPending {
		return fmt.Errorf("%w: scan %s not pausable in status %s", model.ErrInvalidState, scanID, sc.Status)
	}
	updated, err := s.store.UpdateScanStatusIfCurrent(ctx, scanID, sc.Status, model.ScanPausing, "")
	if err != nil {
		return err
	}
	if !updated {
		return fmt.Errorf("%w: scan %s changed before pause", model.ErrInvalidState, scanID)
	}
	s.notifyScanChange(scanID)
	if mode == PauseGraceful {
		s.cancelReg.CancelScan(scanID)
	}
	return s.evaluateScan(ctx, scanID)
}

// Resume continues a paused scan.
func (s *Scheduler) Resume(ctx context.Context, scanID string) error {
	sc, err := s.store.GetScan(ctx, scanID)
	if err != nil {
		return err
	}
	if sc.Status != model.ScanPaused {
		return fmt.Errorf("%w: scan %s not resumable in status %s", model.ErrInvalidState, scanID, sc.Status)
	}
	updated, err := s.store.UpdateScanStatusIfCurrent(ctx, scanID, model.ScanPaused, model.ScanRunning, "")
	if err != nil {
		return err
	}
	if !updated {
		return fmt.Errorf("%w: scan %s changed before resume", model.ErrInvalidState, scanID)
	}
	_ = s.event(ctx, scanID, EvScanResumed, nil)
	s.notifyScanChange(scanID)
	// Jobs queued before the pause become leasable again now that the scan is
	// running; wake idle workers without waiting for the fallback refresh.
	s.q.WakeAll()
	return s.evaluateScan(ctx, scanID)
}

// Cancel aborts a scan: interrupts in-flight jobs and cancels queued jobs.
func (s *Scheduler) Cancel(ctx context.Context, scanID string) error {
	sc, err := s.store.GetScan(ctx, scanID)
	if err != nil {
		return err
	}
	if sc.Status.Terminal() {
		return nil
	}
	updated, err := s.store.UpdateScanStatusIfCurrent(ctx, scanID, sc.Status, model.ScanCancelling, "")
	if err != nil {
		return err
	}
	if !updated {
		return fmt.Errorf("%w: scan %s changed before cancel", model.ErrInvalidState, scanID)
	}
	s.notifyScanChange(scanID)
	s.cancelReg.CancelScan(scanID)
	if _, err := s.q.CancelScan(ctx, scanID); err != nil {
		return err
	}
	return s.evaluateScan(ctx, scanID)
}

// Retry reopens a scan's failed/dead jobs (attempt reset) and reopens the
// stages that own them. See ADR 0006 (retry_scan vs rescan).
func (s *Scheduler) Retry(ctx context.Context, scanID string) error {
	sc, err := s.store.GetScan(ctx, scanID)
	if err != nil {
		return err
	}
	n, err := s.store.RequeueFailedByScan(ctx, scanID)
	if err != nil {
		return err
	}
	if n == 0 {
		return nil
	}
	stages, err := s.store.ListStages(ctx, scanID)
	if err != nil {
		return err
	}
	reopened := map[string]bool{}
	for _, st := range stages {
		counts, err := s.store.CountJobsByStage(ctx, st.ID)
		if err != nil {
			return err
		}
		if st.Status.Terminal() && counts.Active() > 0 {
			if err := s.store.UpdateStageStatus(ctx, st.ID, model.StageRunning, "retry"); err != nil {
				return err
			}
			reopened[st.Name] = true
		}
	}
	// A dependency failure can cancel descendants before they ever create a
	// job. Reopen those descendants or retry would leave the original DAG
	// permanently truncated even after the failed frontier succeeds.
	changed := true
	for changed {
		changed = false
		for _, st := range stages {
			if reopened[st.Name] || st.Status != model.StageCancelled {
				continue
			}
			for _, edge := range st.Inputs {
				if reopened[edge.From] {
					if err := s.store.UpdateStageStatus(ctx, st.ID, model.StagePending, "retry dependency"); err != nil {
						return err
					}
					reopened[st.Name] = true
					changed = true
					break
				}
			}
		}
	}
	updated, err := s.store.UpdateScanStatusIfCurrent(ctx, scanID, sc.Status, model.ScanRunning, "retry")
	if err != nil {
		return err
	}
	if !updated {
		return fmt.Errorf("%w: scan %s changed before retry", model.ErrInvalidState, scanID)
	}
	_ = s.event(ctx, scanID, EvScanResumed, map[string]any{"reason": "retry", "requeued": n})
	s.notifyScanChange(scanID)
	s.q.WakeAll()
	return s.evaluateScan(ctx, scanID)
}
