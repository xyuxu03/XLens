package task

import (
	"context"
)

type Store interface {
	SaveTask(ctx context.Context, t *Task) error
	SaveJob(ctx context.Context, j *Job) error
	GetTask(ctx context.Context, id string) (*Task, error)
	ListActiveTasks(ctx context.Context) ([]*Task, error)
	ListJobsByTask(ctx context.Context, taskID string) ([]*Job, error)
}
