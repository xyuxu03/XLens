package scheduler

import (
	"context"
	"fmt"

	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/pipeline"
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
	if err := s.store.UpdateScanStatus(ctx, scanID, model.ScanPausing, ""); err != nil {
		return err
	}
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
	if err := s.store.UpdateScanStatus(ctx, scanID, model.ScanRunning, ""); err != nil {
		return err
	}
	_ = s.event(ctx, scanID, EvScanResumed, nil)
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
	if err := s.store.UpdateScanStatus(ctx, scanID, model.ScanCancelling, ""); err != nil {
		return err
	}
	s.cancelReg.CancelScan(scanID)
	if _, err := s.q.CancelScan(ctx, scanID); err != nil {
		return err
	}
	return s.evaluateScan(ctx, scanID)
}

// Retry reopens a scan's failed/dead jobs (attempt reset) and reopens the
// stages that own them. See ADR 0006 (retry_scan vs rescan).
func (s *Scheduler) Retry(ctx context.Context, scanID string) error {
	if _, err := s.store.GetScan(ctx, scanID); err != nil {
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
	for _, st := range stages {
		counts, err := s.store.CountJobsByStage(ctx, st.ID)
		if err != nil {
			return err
		}
		if st.Status.Terminal() && counts.Active() > 0 {
			if err := s.store.UpdateStageStatus(ctx, st.ID, model.StageRunning, "retry"); err != nil {
				return err
			}
		}
	}
	if err := s.store.UpdateScanStatus(ctx, scanID, model.ScanRunning, "retry"); err != nil {
		return err
	}
	_ = s.event(ctx, scanID, EvScanResumed, map[string]any{"reason": "retry", "requeued": n})
	return s.evaluateScan(ctx, scanID)
}

// AppendStage adds a stage to a running/terminal scan (mutable DAG). Deps must
// already exist among the scan's stages.
func (s *Scheduler) AppendStage(ctx context.Context, scanID string, st *model.Stage) error {
	sc, err := s.store.GetScan(ctx, scanID)
	if err != nil {
		return err
	}
	if sc.Status == model.ScanCancelling || sc.Status == model.ScanCancelled {
		return fmt.Errorf("scan %s is cancelled", scanID)
	}
	if st.Capability == "" {
		return fmt.Errorf("stage capability is required")
	}
	if _, ok := pipeline.Capability(st.Capability); !ok {
		return fmt.Errorf("unknown capability %q", st.Capability)
	}
	existing, err := s.store.ListStages(ctx, scanID)
	if err != nil {
		return err
	}
	names := map[string]bool{}
	for _, x := range existing {
		names[x.Name] = true
	}
	if st.Name == "" || names[st.Name] {
		return fmt.Errorf("stage name %q empty or already present", st.Name)
	}
	for _, d := range st.Deps {
		if !names[d] {
			return fmt.Errorf("stage dep %q not present", d)
		}
	}
	if st.ID == "" {
		st.ID = "stage_" + s.newID()
	}
	st.ScanID = scanID
	st.Status = model.StagePending
	st.CreatedAt = s.now()
	if err := s.store.CreateStage(ctx, st); err != nil {
		return err
	}
	_ = s.event(ctx, scanID, EvStageAppended, map[string]any{"stage": st.Name, "capability": st.Capability})
	return s.evaluateScan(ctx, scanID)
}
