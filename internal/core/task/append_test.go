package task_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/task"
)

func TestEngineAppendJobsTerminalReject(t *testing.T) {
	e, _, _ := newEngine(t, task.Config{})
	require.NoError(t, e.Register(&fakeExec{name: "ok", fn: func(ctx context.Context, job *task.Job, emit task.EmitFunc) error {
		return nil
	}}))
	tsk := &task.Task{ProjectID: "p1", Kind: "feedback"}
	require.NoError(t, e.SubmitTask(context.Background(), tsk, []*task.Job{{Capability: "ok"}}))
	waitDone(t, e, tsk.ID)

	err := e.AppendJobs(context.Background(), tsk.ID, []*task.Job{{Capability: "ok"}})
	require.ErrorIs(t, err, task.ErrInvalidStatus)
}

func TestEngineAppendJobsWhileRunning(t *testing.T) {
	e, store, _ := newEngine(t, task.Config{})
	release := make(chan struct{})
	require.NoError(t, e.Register(&fakeExec{name: "block", fn: func(ctx context.Context, job *task.Job, emit task.EmitFunc) error {
		select {
		case <-release:
		case <-ctx.Done():
		}
		return nil
	}}))
	require.NoError(t, e.Register(&fakeExec{name: "quick", fn: func(ctx context.Context, job *task.Job, emit task.EmitFunc) error {
		emitFinding(ctx, emit, asset.TypeSubdomain, "feed.scanme.sh")
		return nil
	}}))
	tsk := &task.Task{ProjectID: "p1", Kind: "feedback"}
	require.NoError(t, e.SubmitTask(context.Background(), tsk, []*task.Job{
		{ID: "j1", Capability: "block"},
		{ID: "j2", Capability: "quick"},
	}))

	require.NoError(t, e.AppendJobs(context.Background(), tsk.ID, []*task.Job{
		{ID: "j3", Capability: "quick"},
	}))

	got, err := store.GetTask(context.Background(), tsk.ID)
	require.NoError(t, err)
	require.Equal(t, 3, got.Progress.TotalJobs)

	close(release)
	waitDone(t, e, tsk.ID)

	got, err = store.GetTask(context.Background(), tsk.ID)
	require.NoError(t, err)
	require.Equal(t, task.TaskCompleted, got.Status)
	require.Equal(t, 3, got.Progress.DoneJobs)
	require.Equal(t, 2, got.Progress.Findings)

	jobs, err := store.ListJobsByTask(context.Background(), tsk.ID)
	require.NoError(t, err)
	require.Len(t, jobs, 3)
}
