package scheduler

import (
	"context"
	"sort"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

// driveRecipe executes one persisted phase at a time in stable ordinal order.
// Unlike the legacy DAG path it never re-opens feedback edges and never starts
// sibling stages early. Jobs within the active phase still run concurrently.
func (s *Scheduler) driveRecipe(ctx context.Context, sc *model.Scan, stages []*model.Stage) error {
	maxPasses := len(stages)*2 + 2
	for pass := 0; pass < maxPasses; pass++ {
		stages, err := s.store.ListStages(ctx, sc.ID)
		if err != nil {
			return err
		}
		sort.Slice(stages, func(i, j int) bool {
			if stages[i].Ordinal != stages[j].Ordinal {
				return stages[i].Ordinal < stages[j].Ordinal
			}
			if !stages[i].CreatedAt.Equal(stages[j].CreatedAt) {
				return stages[i].CreatedAt.Before(stages[j].CreatedAt)
			}
			return stages[i].ID < stages[j].ID
		})
		var current *model.Stage
		for _, st := range stages {
			if !st.Status.Terminal() {
				current = st
				break
			}
		}
		if current == nil {
			break
		}
		byName := make(map[string]*model.Stage, len(stages))
		for _, st := range stages {
			byName[st.Name] = st
		}

		if current.Status == model.StagePending {
			if recipeBlocked(stages, current.Ordinal) {
				if err := s.cancelStage(ctx, current, "previous required recipe phase failed"); err != nil {
					return err
				}
				continue
			}
			if depsFailed(current, byName) {
				if err := s.cancelStage(ctx, current, "dependency failed"); err != nil {
					return err
				}
				continue
			}
			if !depsSettled(current, byName) {
				if err := s.store.UpdateStageStatus(ctx, current.ID, model.StageFailed, "recipe dependency order is invalid"); err != nil {
					return err
				}
				_ = s.event(ctx, sc.ID, EvStageFailed, map[string]any{"stage": current.Name, "error": "recipe dependency order is invalid"})
				continue
			}
			if !s.capAvailable(current.Capability) {
				status, eventType := model.StageFailed, EvStageFailed
				if current.Optional {
					status, eventType = model.StageDone, EvStageDone
				}
				if err := s.store.UpdateStageStatus(ctx, current.ID, status, "capability not available"); err != nil {
					return err
				}
				_ = s.event(ctx, sc.ID, eventType, map[string]any{"stage": current.Name, "capability": current.Capability, "skipped": "no executor"})
				continue
			}
			if err := s.materializeStage(ctx, sc, current, stages); err != nil {
				return err
			}
			continue
		}

		counts, err := s.store.CountJobsByStage(ctx, current.ID)
		if err != nil {
			return err
		}
		if err := s.store.UpdateStageProgress(ctx, current.ID, counts.Total, counts.Done, counts.Failed, s.stageFindings(current)); err != nil {
			return err
		}
		if counts.Active() > 0 {
			return s.reportProgress(ctx, sc.ID)
		}
		status, errMsg, typ := model.StageDone, "", EvStageDone
		if current.Status != model.StageRunning {
			status, errMsg, typ = model.StageFailed, "invalid recipe phase status", EvStageFailed
		} else if counts.Dead > 0 {
			status, errMsg, typ = model.StageFailed, "one or more jobs exhausted leases", EvStageFailed
		} else if counts.Failed > 0 && counts.Done == 0 {
			status, errMsg, typ = model.StageFailed, "all jobs failed", EvStageFailed
		}
		if err := s.store.UpdateStageStatus(ctx, current.ID, status, errMsg); err != nil {
			return err
		}
		_ = s.event(ctx, sc.ID, typ, map[string]any{"stage": current.Name})
	}
	return s.settleScan(ctx, sc)
}

// recipeBlocked reports whether a required earlier phase failed. Optional
// phases and explicit on_failure=continue phases are best-effort by design.
func recipeBlocked(stages []*model.Stage, ordinal int) bool {
	for _, st := range stages {
		if st.Ordinal >= ordinal {
			continue
		}
		if st.Optional || st.OnFailure == "continue" {
			continue
		}
		if st.Status == model.StageFailed || st.Status == model.StageCancelled {
			return true
		}
	}
	return false
}
