package worker

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/queue"
	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

type fakeExec struct {
	capability string
	run        func(ctx context.Context, job *model.Job, emit model.EmitFunc) error
}

func (f *fakeExec) Capability() string { return f.capability }
func (f *fakeExec) Execute(ctx context.Context, job *model.Job, emit model.EmitFunc) error {
	return f.run(ctx, job, emit)
}

func seed(t *testing.T, q *queue.Queue, cap string, records []any) {
	t.Helper()
	_, err := q.Enqueue(context.Background(), queue.JobSpec{
		ScanID: "s1", StageID: "st1", Capability: cap, InputKind: "resolve_names", Records: records,
	})
	require.NoError(t, err)
}

func collectEmit() (EmitFactory, *collected) {
	c := &collected{}
	return func(_ context.Context, job *model.Job) (model.EmitFunc, error) {
		return func(ctx context.Context, f asset.Finding) error {
			c.mu.Lock()
			defer c.mu.Unlock()
			c.findings = append(c.findings, f)
			return nil
		}, nil
	}, c
}

type collected struct {
	mu       sync.Mutex
	findings []asset.Finding
}

func TestPoolExecutesAndCompletes(t *testing.T) {
	store := storagetest.Open(t)
	seedWorkerScan(t, store)
	q := NewQ(t, store)
	seed(t, q, "resolve", []any{model.ResolveName{Name: "a.example.com"}})

	emit, c := collectEmit()
	pool := New(q, map[string]model.Executor{
		"resolve": &fakeExec{capability: "resolve", run: func(ctx context.Context, job *model.Job, emit model.EmitFunc) error {
			var names []model.ResolveName
			require.NoError(t, json.Unmarshal(job.Inputs, &names))
			require.Len(t, names, 1)
			return emit(ctx, asset.Finding{Type: asset.TypeSubdomain, Value: names[0].Name})
		}},
	}, emit, Config{Owner: "w", PollInterval: 20 * time.Millisecond, LeaseTTL: time.Second}, nil)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- pool.Run(ctx) }()

	require.Eventually(t, func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		return len(c.findings) == 1
	}, 2*time.Second, 10*time.Millisecond)

	jobs, err := store.ListJobsByStage(context.Background(), "st1")
	require.NoError(t, err)
	require.Len(t, jobs, 1)
	require.Equal(t, model.JobDone, jobs[0].Status)

	cancel()
	require.NoError(t, <-done)
}

func TestPoolRetriesOnFailure(t *testing.T) {
	store := storagetest.Open(t)
	seedWorkerScan(t, store)
	q := NewQ(t, store)
	seed(t, q, "resolve", []any{model.ResolveName{Name: "a.example.com"}})

	calls := atomic.Int32{}
	emit, _ := collectEmit()
	pool := New(q, map[string]model.Executor{
		"resolve": &fakeExec{capability: "resolve", run: func(ctx context.Context, job *model.Job, emit model.EmitFunc) error {
			if calls.Add(1) == 1 {
				return context.DeadlineExceeded
			}
			return nil
		}},
	}, emit, Config{Owner: "w", PollInterval: 20 * time.Millisecond, LeaseTTL: time.Second}, nil)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- pool.Run(ctx) }()

	require.Eventually(t, func() bool { return calls.Load() >= 2 }, 2*time.Second, 10*time.Millisecond)

	jobs, err := store.ListJobsByStage(context.Background(), "st1")
	require.NoError(t, err)
	require.Len(t, jobs, 1)
	require.Equal(t, model.JobDone, jobs[0].Status)
	require.Equal(t, 2, jobs[0].Attempt)

	cancel()
	require.NoError(t, <-done)
}

// A panicking executor must be recovered into a job failure (retried), never
// crash the process (audit P1-1).
func TestPoolRecoversExecutorPanic(t *testing.T) {
	store := storagetest.Open(t)
	seedWorkerScan(t, store)
	q := NewQ(t, store)
	seed(t, q, "resolve", []any{model.ResolveName{Name: "a.example.com"}})

	calls := atomic.Int32{}
	emit, _ := collectEmit()
	pool := New(q, map[string]model.Executor{
		"resolve": &fakeExec{capability: "resolve", run: func(ctx context.Context, job *model.Job, emit model.EmitFunc) error {
			if calls.Add(1) == 1 {
				panic("boom")
			}
			return nil
		}},
	}, emit, Config{Owner: "w", PollInterval: 20 * time.Millisecond, LeaseTTL: time.Second}, nil)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- pool.Run(ctx) }()

	require.Eventually(t, func() bool { return calls.Load() >= 2 }, 2*time.Second, 10*time.Millisecond)

	jobs, err := store.ListJobsByStage(context.Background(), "st1")
	require.NoError(t, err)
	require.Len(t, jobs, 1)
	require.Equal(t, model.JobDone, jobs[0].Status)
	require.Equal(t, 2, jobs[0].Attempt)

	cancel()
	require.NoError(t, <-done)
}

// seedWorkerScan creates a running scan so jobs referencing it are leasable.
func seedWorkerScan(t *testing.T, store *storage.Store) {
	t.Helper()
	storagetest.SeedProject(t, store, "p1")
	if err := store.CreateTargetSet(context.Background(), &model.TargetSet{
		ID: "ts1", ProjectID: "p1", Name: "ts1", Origin: "inline", CreatedAt: time.Now(),
	}, nil); err != nil {
		t.Fatal(err)
	}
	err := store.CreateScan(context.Background(), &model.Scan{
		ID: "s1", ProjectID: "p1", TargetSetID: "ts1", Pipeline: "test",
		Status: model.ScanRunning, CreatedAt: time.Now(),
	})
	require.NoError(t, err)
	require.NoError(t, store.CreateStage(context.Background(), &model.Stage{
		ID: "st1", ScanID: "s1", Name: "st1", Capability: "resolve",
		Status: model.StageRunning, CreatedAt: time.Now(),
	}))
}

// NewQ is a test helper constructing a queue with short lease TTL.
func NewQ(t *testing.T, store *storage.Store) *queue.Queue {
	t.Helper()
	return queue.New(store, queue.WithLeaseTTL(time.Second), queue.WithMaxAttempts(3))
}
