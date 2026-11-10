package model

import (
	"context"
	"encoding/json"
	"time"
)

// BatchStatus is the aggregate state of a multi-target run. Individual
// scans keep their own ScanStatus; the batch is a thin grouping so one noisy
// target cannot block the others.
type BatchStatus string

const (
	BatchPending   BatchStatus = "pending"
	BatchRunning   BatchStatus = "running"
	BatchPartial   BatchStatus = "partial" // some scans failed/cancelled
	BatchCompleted BatchStatus = "completed"
	BatchFailed    BatchStatus = "failed"
	BatchCancelled BatchStatus = "cancelled"
)

func (s BatchStatus) Terminal() bool {
	switch s {
	case BatchPartial, BatchCompleted, BatchFailed, BatchCancelled:
		return true
	}
	return false
}

// Batch groups independent per-target scans created from one submission.
type Batch struct {
	ID        string `json:"id"`
	Seq       int    `json:"seq"`
	ProjectID string `json:"project_id"`
	Name      string `json:"name"`
	Strategy  string `json:"strategy"`
	Preset    string `json:"preset,omitempty"`
	// Params/Override are the original strategy controls, kept so a batch can
	// be inspected or replayed without re-reading each child scan snapshot.
	Params   json.RawMessage `json:"params,omitempty"`
	Override json.RawMessage `json:"override,omitempty"`
	Status   BatchStatus     `json:"status"`
	// TargetCount is the number of requested targets; ScanIDs is resolved on
	// read from the scans table (not persisted) so a partial create is visible.
	TargetCount int        `json:"target_count"`
	ScanIDs     []string   `json:"scan_ids,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	FinishedAt  *time.Time `json:"finished_at,omitempty"`
}

// BatchStore persists batches. It is optional (like PipelineStore) so minimal
// test stores without batch support still satisfy model.Store.
type BatchStore interface {
	CreateBatch(ctx context.Context, b *Batch) error
	GetBatch(ctx context.Context, id string) (*Batch, error)
	GetBatchBySeq(ctx context.Context, seq int) (*Batch, error)
	ListBatches(ctx context.Context, projectID string, limit, offset int) ([]*Batch, error)
	UpdateBatchStatus(ctx context.Context, id string, status BatchStatus, finishedAt *time.Time) error
}
