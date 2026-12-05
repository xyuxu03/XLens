package worker

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

type resizeQueue struct {
	mu   sync.Mutex
	jobs []*model.Job
	done atomic.Int32
}

func (q *resizeQueue) enqueue(id string) {
	q.mu.Lock()
	q.jobs = append(q.jobs, &model.Job{ID: id, Capability: "cap", ScanID: "s", StageID: "st", LeaseToken: "lease-" + id, MaxAttempts: 1, Status: model.JobQueued})
	q.mu.Unlock()
}

func (q *resizeQueue) Lease(ctx context.Context, capability, _ string) (*model.Job, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.jobs) == 0 {
		return nil, model.ErrNotFound
	}
	job := q.jobs[0]
	q.jobs = q.jobs[1:]
	return job, nil
}

func (q *resizeQueue) MarkRunning(context.Context, string, string, string) error { return nil }
func (q *resizeQueue) Heartbeat(context.Context, string, string, string) error   { return nil }
func (q *resizeQueue) Complete(context.Context, string, string, string) error {
	q.done.Add(1)
	return nil
}
func (q *resizeQueue) Fail(context.Context, string, string, string, string, bool) error {
	q.done.Add(1)
	return nil
}

type blockingResizeExec struct {
	started chan struct{}
	release chan struct{}
	active  atomic.Int32
	max     atomic.Int32
}

func (e *blockingResizeExec) Capability() string { return "cap" }
func (e *blockingResizeExec) Execute(ctx context.Context, _ *model.Job, _ model.EmitFunc) error {
	cur := e.active.Add(1)
	for {
		old := e.max.Load()
		if cur <= old || e.max.CompareAndSwap(old, cur) {
			break
		}
	}
	select {
	case e.started <- struct{}{}:
	default:
	}
	select {
	case <-e.release:
	case <-ctx.Done():
	}
	e.active.Add(-1)
	return nil
}

func resizeEmit(_ context.Context, _ *model.Job) (model.EmitFunc, error) {
	return func(context.Context, asset.Finding) error { return nil }, nil
}

func newResizePool(q JobQueue, exec model.Executor, slots map[string]int) *Pool {
	return New(q, map[string]model.Executor{"cap": exec}, resizeEmit, Config{
		Owner: "resize-test", Slots: slots, PollInterval: 5 * time.Millisecond,
		LeaseTTL: time.Second, HeartbeatEvery: 20 * time.Millisecond,
	}, nil)
}

func waitStarted(t *testing.T, ch <-chan struct{}, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		select {
		case <-ch:
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for %d/%d starts", i+1, n)
		}
	}
}

func TestResizeGrowAndShrinkPreservesInflightJob(t *testing.T) {
	q := &resizeQueue{}
	exec := &blockingResizeExec{started: make(chan struct{}, 16), release: make(chan struct{})}
	pool := newResizePool(q, exec, map[string]int{"cap": 1})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- pool.Run(ctx) }()

	q.enqueue("j1")
	waitStarted(t, exec.started, 1)
	require.NoError(t, pool.ResizeSlots("cap", 3))
	q.enqueue("j2")
	q.enqueue("j3")
	target, err := pool.TargetSlots("cap")
	require.NoError(t, err)
	require.Equal(t, 3, target)
	waitStarted(t, exec.started, 2)
	require.Equal(t, int32(3), exec.max.Load())

	// Shrink while all three jobs are in flight. The in-flight jobs must not
	// be cancelled; excess workers exit only after Execute returns.
	require.NoError(t, pool.ResizeSlots("cap", 1))
	require.Equal(t, int32(3), exec.active.Load())
	close(exec.release)

	require.Eventually(t, func() bool { return q.done.Load() == 3 }, 2*time.Second, 5*time.Millisecond)
	require.Eventually(t, func() bool { return exec.active.Load() == 0 }, 2*time.Second, 5*time.Millisecond)

	// After the shrink, a new job is served by exactly one worker.
	q.enqueue("j4")
	waitStarted(t, exec.started, 1)
	require.Eventually(t, func() bool { return q.done.Load() == 4 }, 2*time.Second, 5*time.Millisecond)

	cancel()
	require.NoError(t, <-done)
}

func TestResizeZeroSlotsAndRegrow(t *testing.T) {
	q := &resizeQueue{}
	exec := &blockingResizeExec{started: make(chan struct{}, 4), release: make(chan struct{})}
	pool := newResizePool(q, exec, map[string]int{"cap": 0})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- pool.Run(ctx) }()

	q.enqueue("j1")
	select {
	case <-exec.started:
		t.Fatal("zero-slot capability must not lease")
	case <-time.After(30 * time.Millisecond):
	}

	require.NoError(t, pool.ResizeSlots("cap", 1))
	waitStarted(t, exec.started, 1)
	close(exec.release)
	require.Eventually(t, func() bool { return q.done.Load() == 1 }, 2*time.Second, 5*time.Millisecond)

	// Shrink to zero while the pool remains alive, then grow again.
	require.NoError(t, pool.ResizeSlots("cap", 0))
	require.NoError(t, pool.ResizeSlots("cap", 2))
	q.enqueue("j2")
	q.enqueue("j3")
	waitStarted(t, exec.started, 2)
	require.Eventually(t, func() bool { return q.done.Load() == 3 }, 2*time.Second, 5*time.Millisecond)

	cancel()
	require.NoError(t, <-done)
}

func TestResizeContextCancelStopsAllWorkers(t *testing.T) {
	q := &resizeQueue{}
	exec := &blockingResizeExec{started: make(chan struct{}, 8), release: make(chan struct{})}
	pool := newResizePool(q, exec, map[string]int{"cap": 4})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- pool.Run(ctx) }()
	for i := 0; i < 4; i++ {
		q.enqueue("ctx-" + string(rune('a'+i)))
	}
	waitStarted(t, exec.started, 4)
	require.Equal(t, int32(4), exec.active.Load())
	cancel()
	require.NoError(t, <-done)
	require.Zero(t, exec.active.Load())
	require.ErrorIs(t, pool.ResizeSlots("cap", 1), ErrPoolStopped)
}

func TestResizeValidationAndBeforeRun(t *testing.T) {
	q := &resizeQueue{}
	exec := &blockingResizeExec{started: make(chan struct{}, 1), release: make(chan struct{})}
	pool := newResizePool(q, exec, map[string]int{"cap": 1})
	require.ErrorIs(t, pool.ResizeSlots("missing", 1), ErrUnknownCapability)
	require.ErrorIs(t, pool.ResizeSlots("cap", -1), ErrInvalidSlots)
	require.ErrorIs(t, pool.ResizeSlots("cap", MaxSlotsPerCapability+1), ErrInvalidSlots)
	require.NoError(t, pool.ResizeSlots("cap", 0))

	badConfig := newResizePool(q, exec, map[string]int{"missing": 1})
	require.ErrorIs(t, badConfig.Run(context.Background()), ErrUnknownCapability)
	badConfig = newResizePool(q, exec, map[string]int{"cap": -1})
	require.ErrorIs(t, badConfig.Run(context.Background()), ErrInvalidSlots)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- pool.Run(ctx) }()
	cancel()
	require.NoError(t, <-done)
}

func TestResizeConcurrentNoRace(t *testing.T) {
	q := &resizeQueue{}
	exec := &blockingResizeExec{started: make(chan struct{}, 64), release: make(chan struct{})}
	pool := newResizePool(q, exec, map[string]int{"cap": 1})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- pool.Run(ctx) }()

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				if err := pool.ResizeSlots("cap", (i+j)%5); err != nil && !errorsIsStopped(err) {
					t.Errorf("resize: %v", err)
					return
				}
			}
		}(i)
	}
	wg.Wait()
	require.NoError(t, pool.ResizeSlots("cap", 1))
	q.enqueue("final")
	select {
	case <-exec.started:
	case <-time.After(2 * time.Second):
		t.Fatal("worker did not start after concurrent resizes")
	}
	close(exec.release)
	cancel()
	require.NoError(t, <-done)
}

func errorsIsStopped(err error) bool {
	return err == ErrPoolStopped
}
