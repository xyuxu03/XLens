package pipeline

import (
	"context"
	"errors"
	"sync"

	"github.com/xyuxu/xlens/internal/core/task"
)

var ErrSubmitterNotReady = errors.New("pipeline submitter not ready")

type LazySubmitter struct {
	mu    sync.RWMutex
	inner JobSubmitter
}

func (l *LazySubmitter) Set(js JobSubmitter) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.inner = js
}

func (l *LazySubmitter) AppendJobs(ctx context.Context, taskID string, jobs []*task.Job) error {
	l.mu.RLock()
	defer l.mu.RUnlock()
	if l.inner == nil {
		return ErrSubmitterNotReady
	}
	return l.inner.AppendJobs(ctx, taskID, jobs)
}
