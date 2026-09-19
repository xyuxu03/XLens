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
	ID         string
	ProjectID  string
	Kind       string
	Params     map[string]any
	Status     TaskStatus
	PartialOK  bool
	Error      string
	Progress   Progress
	Stats      map[string]any
	CreatedAt  time.Time
	StartedAt  time.Time
	FinishedAt time.Time
}

type Job struct {
	ID          string
	TaskID      string
	Capability  string
	Params      map[string]any
	InputRefs   []string
	Status      JobStatus
	Attempt     int
	MaxAttempts int
	Error       string
	CreatedAt   time.Time
	StartedAt   time.Time
	FinishedAt  time.Time
}
