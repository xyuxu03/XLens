package task

import "time"

type TaskStatus string

const (
	TaskPending    TaskStatus = "pending"
	TaskPlanning   TaskStatus = "planning"
	TaskRunning    TaskStatus = "running"
	TaskCancelling TaskStatus = "cancelling"
	TaskCompleted  TaskStatus = "completed"
	TaskCancelled  TaskStatus = "cancelled"
	TaskFailed     TaskStatus = "failed"
)

func (s TaskStatus) Terminal() bool {
	switch s {
	case TaskCompleted, TaskCancelled, TaskFailed:
		return true
	}
	return false
}

type JobStatus string

const (
	JobPending   JobStatus = "pending"
	JobRunning   JobStatus = "running"
	JobDone      JobStatus = "done"
	JobFailed    JobStatus = "failed"
	JobCancelled JobStatus = "cancelled"
)

func (s JobStatus) Terminal() bool {
	switch s {
	case JobDone, JobFailed, JobCancelled:
		return true
	}
	return false
}

type Progress struct {
	TotalJobs     int `json:"total_jobs"`
	DoneJobs      int `json:"done_jobs"`
	FailedJobs    int `json:"failed_jobs"`
	CancelledJobs int `json:"cancelled_jobs"`
	Findings      int `json:"findings"`
}

type Task struct {
	ID         string         `json:"id"`
	ProjectID  string         `json:"project_id"`
	Kind       string         `json:"kind"`
	Params     map[string]any `json:"params,omitempty"`
	Status     TaskStatus     `json:"status"`
	PartialOK  bool           `json:"partial_ok"`
	Error      string         `json:"error,omitempty"`
	Progress   Progress       `json:"progress"`
	Stats      map[string]any `json:"stats,omitempty"`
	CreatedAt  time.Time      `json:"created_at"`
	StartedAt  time.Time      `json:"started_at,omitempty"`
	FinishedAt time.Time      `json:"finished_at,omitempty"`
}

type Job struct {
	ID          string         `json:"id"`
	TaskID      string         `json:"task_id"`
	Capability  string         `json:"capability"`
	Params      map[string]any `json:"params,omitempty"`
	InputRefs   []string       `json:"input_refs,omitempty"`
	Status      JobStatus      `json:"status"`
	Attempt     int            `json:"attempt"`
	MaxAttempts int            `json:"max_attempts"`
	Error       string         `json:"error,omitempty"`
	CreatedAt   time.Time      `json:"created_at"`
	StartedAt   time.Time      `json:"started_at,omitempty"`
	FinishedAt  time.Time      `json:"finished_at,omitempty"`
}
