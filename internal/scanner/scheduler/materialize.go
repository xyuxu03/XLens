package scheduler

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/pipeline"
	"github.com/xyuxu/xlens/internal/scanner/policy"
	"github.com/xyuxu/xlens/internal/scanner/queue"
)

// materializeStage marks a stage running and materializes all currently
// available inputs into jobs (incrementally, via cursors).
func (s *Scheduler) materializeStage(ctx context.Context, sc *model.Scan, st *model.Stage, stages []*model.Stage) error {
	if err := s.store.UpdateStageStatus(ctx, st.ID, model.StageRunning, ""); err != nil {
		return err
	}
	_ = s.event(ctx, sc.ID, EvStageStarted, map[string]any{"stage": st.Name, "capability": st.Capability})
	if err := s.fillStage(ctx, sc, st, stages); err != nil {
		// A materialization failure is terminal for the stage. Returning the
		// error would leave the stage Running (set above); the next tick
		// would then see no active jobs and settle it as Done, masking the
		// failure. Mark it failed and emit the stage event instead.
		msg := fmt.Sprintf("materialize stage %s: %v", st.Name, err)
		if uerr := s.store.UpdateStageStatus(ctx, st.ID, model.StageFailed, msg); uerr != nil {
			return uerr
		}
		_ = s.event(ctx, sc.ID, EvStageFailed, map[string]any{"stage": st.Name, "error": msg})
		return nil
	}
	return s.refreshStage(ctx, st.ID)
}

// fillStage reads new inputs for each edge since its cursor and enqueues jobs.
func (s *Scheduler) fillStage(ctx context.Context, sc *model.Scan, st *model.Stage, stages []*model.Stage) error {
	byName := map[string]*model.Stage{}
	for _, x := range stages {
		byName[x.Name] = x
	}
	info, ok := pipeline.Capability(st.Capability)
	if !ok {
		return fmt.Errorf("stage %s: unknown capability %q", st.Name, st.Capability)
	}
	batch := st.Batch
	if batch <= 0 {
		batch = DefaultBatchSize
	}
	total := 0
	for _, edge := range st.Inputs {
		source := edge.From
		cursorKey := materializeCursorKey(source)
		lastSeq, err := s.store.GetStageCursor(ctx, st.ID, cursorKey)
		if err != nil {
			return err
		}
		for {
			records, newSeq, err := s.readSource(ctx, sc, source, lastSeq, byName)
			if err != nil {
				return err
			}
			if len(records) == 0 {
				break
			}
			converted, err := convertRecords(edge.Convert, records)
			if err != nil {
				return fmt.Errorf("stage %s edge %s: %w", st.Name, source, err)
			}
			n, err := s.enqueueBatches(ctx, sc, st, string(info.Contract.Input), converted, batch)
			if err != nil {
				return err
			}
			total += n
			if err := s.store.SetStageCursor(ctx, st.ID, cursorKey, newSeq); err != nil {
				return err
			}
			// PageSize bounds one database read, not the number of records a
			// stage may consume. Advancing only one page and then settling the
			// stage silently orphaned every later brute candidate.
			lastSeq = newSeq
			if len(records) < s.cfg.PageSize {
				break
			}
		}
	}
	if total > 0 {
		_ = s.event(ctx, sc.ID, EvJobsEnqueued, map[string]any{"stage": st.Name, "jobs": total})
	}
	return nil
}

// readSource reads records newer than sinceSeq from target_set or an upstream
// stage. It returns the converted-or-raw JSON records and the new cursor value.
func (s *Scheduler) readSource(ctx context.Context, sc *model.Scan, source string, sinceSeq int64, byName map[string]*model.Stage) ([]json.RawMessage, int64, error) {
	if source == pipeline.TargetSetSource {
		page, err := s.store.ListTargets(ctx, sc.TargetSetID, sinceSeq, s.cfg.PageSize)
		if err != nil {
			return nil, sinceSeq, err
		}
		out := make([]json.RawMessage, 0, len(page))
		seq := sinceSeq
		for _, t := range page {
			b, err := json.Marshal(t)
			if err != nil {
				return nil, seq, err
			}
			out = append(out, b)
			seq = int64(t.Seq)
		}
		return out, seq, nil
	}
	up, ok := byName[source]
	if !ok {
		return nil, sinceSeq, fmt.Errorf("unknown input source %q", source)
	}
	page, err := s.store.ListStageOutputs(ctx, up.ID, sinceSeq, s.cfg.PageSize)
	if err != nil {
		return nil, sinceSeq, err
	}
	out := make([]json.RawMessage, 0, len(page))
	seq := sinceSeq
	for _, o := range page {
		out = append(out, o.Record)
		seq = o.Seq
	}
	return out, seq, nil
}

// enqueueBatches splits records into job-sized batches and enqueues them in
// one transactional batch call per stage.
func (s *Scheduler) enqueueBatches(ctx context.Context, sc *model.Scan, st *model.Stage, inputKind string, records []json.RawMessage, batch int) (int, error) {
	maxAttempts := 0
	if len(st.Policy) > 0 {
		var execution policy.ExecutionPolicy
		if err := json.Unmarshal(st.Policy, &execution); err != nil {
			return 0, fmt.Errorf("decode stage execution policy: %w", err)
		}
		// Retry means additional attempts after the first execution. In
		// particular retry=0 must still permit exactly one attempt.
		maxAttempts = execution.Retry + 1
	}
	specs := make([]queue.JobSpec, 0, (len(records)+batch-1)/batch)
	for start := 0; start < len(records); start += batch {
		end := start + batch
		if end > len(records) {
			end = len(records)
		}
		chunk := make([]any, 0, end-start)
		for _, r := range records[start:end] {
			chunk = append(chunk, r)
		}
		specs = append(specs, queue.JobSpec{
			ScanID:      sc.ID,
			StageID:     st.ID,
			Capability:  st.Capability,
			InputKind:   inputKind,
			Records:     chunk,
			MaxAttempts: maxAttempts,
			// The stage policy (execution + proxy, ADR 0008) rides on the job
			// so executors can wire engine options without a store lookup.
			Policy: st.Policy,
		})
	}
	return s.q.EnqueueBatch(ctx, specs)
}

// refreshStage recomputes per-stage job counts. Stage settling (done/failed)
// happens in driveRunning, which also knows the dependency graph.
func (s *Scheduler) refreshStage(ctx context.Context, stageID string) error {
	st, err := s.store.GetStage(ctx, stageID)
	if err != nil {
		return err
	}
	counts, err := s.store.CountJobsByStage(ctx, stageID)
	if err != nil {
		return err
	}
	return s.store.UpdateStageProgress(ctx, stageID, counts.Total, counts.Done, counts.Failed, s.stageFindings(st))
}

func materializeCursorKey(source string) string {
	if source == pipeline.TargetSetSource {
		return "target_set"
	}
	return "stage:" + source
}

// convertRecords applies an explicit converter (empty = identity).
func convertRecords(convert string, records []json.RawMessage) ([]json.RawMessage, error) {
	if convert == "" {
		return records, nil
	}
	cv, ok := pipeline.ConverterByName(convert)
	if !ok {
		return nil, fmt.Errorf("unknown converter %q", convert)
	}
	return cv.Fn(records)
}
