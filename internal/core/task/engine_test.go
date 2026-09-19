package task_test

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/event"
	"github.com/xyuxu/xlens/internal/core/task"
	"github.com/xyuxu/xlens/internal/storage/mem"
)

type fakeExec struct {
	name string
	fn   func(ctx context.Context, job *task.Job, emit task.EmitFunc) error
}

func (f *fakeExec) Capability() string { return f.name }

func (f *fakeExec) Execute(ctx context.Context, job *task.Job, emit task.EmitFunc) error {
	return f.fn(ctx, job, emit)
}

func emitFinding(ctx context.Context, emit task.EmitFunc, typ asset.Type, value string) {
	_ = emit(ctx, asset.Finding{Type: typ, Value: value, Source: "test"})
}

func newEngine(t *testing.T, cfg task.Config) (*task.Engine, *mem.Store, *event.Bus) {
	t.Helper()
	store := mem.New()
	bus := event.NewBus()
	graph := asset.NewGraph(store, slog.New(slog.DiscardHandler))
	e := task.New(cfg, store, graph, bus, slog.New(slog.DiscardHandler))
	require.NoError(t, e.Start(context.Background()))
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = e.Shutdown(ctx)
	})
	return e, store, bus
}

func waitDone(t *testing.T, e *task.Engine, taskID string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	require.NoError(t, e.Wait(ctx, taskID))
}

func TestEngineHappyPath(t *testing.T) {
	e, store, bus := newEngine(t, task.Config{})
	require.NoError(t, e.Register(&fakeExec{name: "echo", fn: func(ctx context.Context, job *task.Job, emit task.EmitFunc) error {
		emitFinding(ctx, emit, asset.TypeSubdomain, "www.scanme.sh")
		emitFinding(ctx, emit, asset.TypeSubdomain, "api.scanme.sh")
		return nil
	}}))

	sub := bus.Subscribe(event.SubscribeAll)
	tsk := &task.Task{ProjectID: "p1", Kind: "capability:echo"}
	j1 := &task.Job{Capability: "echo", Params: map[string]any{"q": 1}}
	j2 := &task.Job{Capability: "echo", Params: map[string]any{"q": 2}}
	require.NoError(t, e.SubmitTask(context.Background(), tsk, []*task.Job{j1, j2}))
	waitDone(t, e, tsk.ID)

	got, err := store.GetTask(context.Background(), tsk.ID)
	require.NoError(t, err)
	require.Equal(t, task.TaskCompleted, got.Status)
	require.False(t, got.PartialOK)
	require.Equal(t, 2, got.Progress.TotalJobs)
	require.Equal(t, 2, got.Progress.DoneJobs)
	require.Equal(t, 4, got.Progress.Findings)

	jobs, err := store.ListJobsByTask(context.Background(), tsk.ID)
	require.NoError(t, err)
	require.Len(t, jobs, 2)
	for _, j := range jobs {
		require.Equal(t, task.JobDone, j.Status)
		require.Equal(t, 1, j.Attempt)
	}

	assets, err := store.ListAssets(context.Background(), asset.AssetQuery{TaskID: tsk.ID})
	require.NoError(t, err)
	require.Len(t, assets, 2)

	deadline := time.Now().Add(2 * time.Second)
	sawCompleted := false
	for time.Now().Before(deadline) && !sawCompleted {
		select {
		case ev, ok := <-sub.C():
			require.True(t, ok)
			if ev.Type == event.TypeTaskStatus {
				m, _ := ev.Payload.(map[string]any)
				if m["status"] == task.TaskCompleted {
					sawCompleted = true
				}
			}
		case <-time.After(50 * time.Millisecond):
		}
	}
	require.True(t, sawCompleted, "expected completed task_status event")
	sub.Unsubscribe()
}

func TestEnginePartialFailure(t *testing.T) {
	e, store, _ := newEngine(t, task.Config{})
	require.NoError(t, e.Register(&fakeExec{name: "ok", fn: func(ctx context.Context, job *task.Job, emit task.EmitFunc) error {
		emitFinding(ctx, emit, asset.TypeSubdomain, "www.scanme.sh")
		return nil
	}}))
	require.NoError(t, e.Register(&fakeExec{name: "bad", fn: func(ctx context.Context, job *task.Job, emit task.EmitFunc) error {
		return errors.New("permanent boom")
	}}))

	tsk := &task.Task{ProjectID: "p1", Kind: "mixed"}
	require.NoError(t, e.SubmitTask(context.Background(), tsk, []*task.Job{
		{Capability: "ok"},
		{Capability: "bad"},
	}))
	waitDone(t, e, tsk.ID)

	got, err := store.GetTask(context.Background(), tsk.ID)
	require.NoError(t, err)
	require.Equal(t, task.TaskCompleted, got.Status)
	require.True(t, got.PartialOK)
	require.Equal(t, 1, got.Progress.DoneJobs)
	require.Equal(t, 1, got.Progress.FailedJobs)
	require.Equal(t, 1, got.Progress.Findings)
}

func TestEngineAllJobsFail(t *testing.T) {
	e, store, _ := newEngine(t, task.Config{})
	require.NoError(t, e.Register(&fakeExec{name: "bad", fn: func(ctx context.Context, job *task.Job, emit task.EmitFunc) error {
		return errors.New("nope")
	}}))
	tsk := &task.Task{ProjectID: "p1", Kind: "all-bad"}
	require.NoError(t, e.SubmitTask(context.Background(), tsk, []*task.Job{{Capability: "bad"}}))
	waitDone(t, e, tsk.ID)

	got, err := store.GetTask(context.Background(), tsk.ID)
	require.NoError(t, err)
	require.Equal(t, task.TaskFailed, got.Status)
	require.Equal(t, 1, got.Progress.FailedJobs)
}

func TestEngineTransientRetry(t *testing.T) {
	e, store, _ := newEngine(t, task.Config{DefaultMaxAttempts: 3})
	var calls atomic.Int32
	require.NoError(t, e.Register(&fakeExec{name: "flaky", fn: func(ctx context.Context, job *task.Job, emit task.EmitFunc) error {
		n := calls.Add(1)
		if n < 3 {
			return task.MarkTransient(errors.New("flaky network"))
		}
		emitFinding(ctx, emit, asset.TypeSubdomain, "ok.scanme.sh")
		return nil
	}}))
	tsk := &task.Task{ProjectID: "p1", Kind: "retry"}
	require.NoError(t, e.SubmitTask(context.Background(), tsk, []*task.Job{{Capability: "flaky"}}))
	waitDone(t, e, tsk.ID)

	require.EqualValues(t, 3, calls.Load())
	jobs, err := store.ListJobsByTask(context.Background(), tsk.ID)
	require.NoError(t, err)
	require.Len(t, jobs, 1)
	require.Equal(t, task.JobDone, jobs[0].Status)
	require.Equal(t, 3, jobs[0].Attempt)

	got, err := store.GetTask(context.Background(), tsk.ID)
	require.NoError(t, err)
	require.Equal(t, task.TaskCompleted, got.Status)
	require.Equal(t, 1, got.Progress.Findings)
}

func TestEngineCancel(t *testing.T) {
	e, store, _ := newEngine(t, task.Config{})
	require.NoError(t, e.Register(&fakeExec{name: "block", fn: func(ctx context.Context, job *task.Job, emit task.EmitFunc) error {
		emitFinding(ctx, emit, asset.TypeSubdomain, "early.scanme.sh")
		<-ctx.Done()
		return ctx.Err()
	}}))
	tsk := &task.Task{ProjectID: "p1", Kind: "cancel"}
	require.NoError(t, e.SubmitTask(context.Background(), tsk, []*task.Job{{Capability: "block"}}))

	time.Sleep(200 * time.Millisecond)
	require.NoError(t, e.CancelTask(context.Background(), tsk.ID))
	waitDone(t, e, tsk.ID)

	got, err := store.GetTask(context.Background(), tsk.ID)
	require.NoError(t, err)
	require.Equal(t, task.TaskCancelled, got.Status)

	jobs, err := store.ListJobsByTask(context.Background(), tsk.ID)
	require.NoError(t, err)
	require.Equal(t, task.JobCancelled, jobs[0].Status)

	assets, err := store.ListAssets(context.Background(), asset.AssetQuery{TaskID: tsk.ID})
	require.NoError(t, err)
	require.Len(t, assets, 1)
}

func TestEngineTimeoutFails(t *testing.T) {
	cfg := task.Config{
		Capabilities: map[string]task.CapabilityConfig{
			"slow": {Timeout: 50 * time.Millisecond, MaxAttempts: 1},
		},
	}
	e, store, _ := newEngine(t, cfg)
	require.NoError(t, e.Register(&fakeExec{name: "slow", fn: func(ctx context.Context, job *task.Job, emit task.EmitFunc) error {
		<-ctx.Done()
		return ctx.Err()
	}}))
	tsk := &task.Task{ProjectID: "p1", Kind: "timeout"}
	require.NoError(t, e.SubmitTask(context.Background(), tsk, []*task.Job{{Capability: "slow"}}))
	waitDone(t, e, tsk.ID)

	got, err := store.GetTask(context.Background(), tsk.ID)
	require.NoError(t, err)
	require.Equal(t, task.TaskFailed, got.Status)

	jobs, err := store.ListJobsByTask(context.Background(), tsk.ID)
	require.NoError(t, err)
	require.Equal(t, task.JobFailed, jobs[0].Status)
	require.Equal(t, 1, jobs[0].Attempt)
}

func TestEngineRecovery(t *testing.T) {
	store := mem.New()
	bus := event.NewBus()
	graph := asset.NewGraph(store, slog.New(slog.DiscardHandler))

	old := &task.Task{ID: "t-old", ProjectID: "p1", Kind: "x", Status: task.TaskRunning}
	require.NoError(t, store.SaveTask(context.Background(), old))
	require.NoError(t, store.SaveJob(context.Background(), &task.Job{ID: "j-old", TaskID: "t-old", Capability: "echo", Status: task.JobRunning}))

	e := task.New(task.Config{}, store, graph, bus, slog.New(slog.DiscardHandler))
	require.NoError(t, e.Start(context.Background()))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = e.Shutdown(ctx)

	got, err := store.GetTask(context.Background(), "t-old")
	require.NoError(t, err)
	require.Equal(t, task.TaskFailed, got.Status)
	require.True(t, got.PartialOK)
	require.Contains(t, got.Error, "interrupted")

	jobs, err := store.ListJobsByTask(context.Background(), "t-old")
	require.NoError(t, err)
	require.Equal(t, task.JobFailed, jobs[0].Status)
}

func TestEngineSubmitValidation(t *testing.T) {
	e, _, _ := newEngine(t, task.Config{})
	require.ErrorIs(t, e.SubmitTask(context.Background(), nil, nil), task.ErrBadRequest)
	require.ErrorIs(t, e.SubmitTask(context.Background(), &task.Task{ProjectID: "p1"}, nil), task.ErrBadRequest)
	bad := &task.Task{ProjectID: "p1", Status: task.TaskCompleted}
	require.ErrorIs(t, e.SubmitTask(context.Background(), bad, []*task.Job{{Capability: "x"}}), task.ErrInvalidStatus)
	require.ErrorIs(t, e.CancelTask(context.Background(), "no-such-task"), task.ErrNotFound)

	require.NoError(t, e.Register(&fakeExec{name: "dup", fn: func(ctx context.Context, job *task.Job, emit task.EmitFunc) error { return nil }}))
	err := e.Register(&fakeExec{name: "dup", fn: func(ctx context.Context, job *task.Job, emit task.EmitFunc) error { return nil }})
	require.ErrorIs(t, err, task.ErrDuplicateCapability)
}
