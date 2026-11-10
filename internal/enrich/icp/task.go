package icp

import (
	"context"
	"time"
)

// TaskStatus is the lifecycle of an asynchronous ICP lookup.
type TaskStatus string

const (
	TaskPending   TaskStatus = "pending"
	TaskRunning   TaskStatus = "running"
	TaskCompleted TaskStatus = "completed"
	TaskFailed    TaskStatus = "failed"
	TaskStopped   TaskStatus = "stopped"
)

func (s TaskStatus) Terminal() bool {
	switch s {
	case TaskCompleted, TaskFailed, TaskStopped:
		return true
	}
	return false
}

// Task is one asynchronous ICP query (a domain, company name or filing
// number). Results are stored with the task so the console can list, inspect
// and export them long after the query finished.
type Task struct {
	ID          string     `json:"id"`
	Seq         int        `json:"seq"`
	ProjectID   string     `json:"project_id,omitempty"`
	Name        string     `json:"name,omitempty"`
	Query       string     `json:"query"`
	QueryType   string     `json:"query_type"`
	Status      TaskStatus `json:"status"`
	Total       int        `json:"total"`
	RecordCount int        `json:"record_count"`
	Pages       int        `json:"pages"`
	MaxPages    int        `json:"max_pages,omitempty"`
	Error       string     `json:"error,omitempty"`
	Records     []Record   `json:"records,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	StartedAt   *time.Time `json:"started_at,omitempty"`
	FinishedAt  *time.Time `json:"finished_at,omitempty"`
}

// TaskQuery filters the task list.
type TaskQuery struct {
	ProjectID string
	Status    string
	Query     string
	Limit     int
	Offset    int
}

// TaskStore persists ICP tasks. Implemented by storage.ICPRepo; optional so
// minimal test stores still satisfy the service aggregate.
type TaskStore interface {
	CreateICPTask(ctx context.Context, t *Task) error
	GetICPTask(ctx context.Context, id string) (*Task, error)
	GetICPTaskBySeq(ctx context.Context, seq int) (*Task, error)
	ListICPTasks(ctx context.Context, q TaskQuery) ([]*Task, error)
	CountICPTasks(ctx context.Context, q TaskQuery) (int, error)
	UpdateICPTask(ctx context.Context, t *Task) error
	DeleteICPTask(ctx context.Context, id string) error
}
