// Package count provides in-process shared counters for the scanner core.
// The stage findings counter bridges the worker emit path and the scheduler:
// every finding ingested by a merger bumps the counter of its stage, and the
// scheduler folds the counter into Stage.Findings when reporting progress
// (persisted via UpdateStageProgress, so restarts keep the stored value).
package count

import (
	"sync"
	"sync/atomic"
)

// StageFindings is a concurrency-safe per-stage findings counter.
type StageFindings struct {
	m sync.Map // stageID -> *atomic.Int64
}

// NewStageFindings builds an empty counter.
func NewStageFindings() *StageFindings { return &StageFindings{} }

// Inc increments the findings counter of a stage.
func (c *StageFindings) Inc(stageID string) {
	if c == nil || stageID == "" {
		return
	}
	v, _ := c.m.LoadOrStore(stageID, new(atomic.Int64))
	v.(*atomic.Int64).Add(1)
}

// Get returns the current findings counter of a stage.
func (c *StageFindings) Get(stageID string) int {
	if c == nil {
		return 0
	}
	v, ok := c.m.Load(stageID)
	if !ok {
		return 0
	}
	return int(v.(*atomic.Int64).Load())
}
