package worker_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/queue"
	"github.com/xyuxu/xlens/internal/scanner/worker"
	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

type lostLeaseStore struct{ *storage.Store }

func (s lostLeaseStore) Heartbeat(context.Context, string, string, string, time.Duration) error {
	return model.ErrLeaseLost
}

type leaseProbeExecutor struct {
	started    chan struct{}
	finished   chan struct{}
	once       sync.Once
	contextErr error
}

func (e *leaseProbeExecutor) Capability() string { return "resolve" }
func (e *leaseProbeExecutor) Execute(ctx context.Context, _ *model.Job, _ model.EmitFunc) error {
	e.once.Do(func() { close(e.started) })
	select {
	case <-ctx.Done():
		e.contextErr = ctx.Err()
	case <-time.After(2 * time.Second):
	}
	close(e.finished)
	return ctx.Err()
}

func TestLostLeaseCancelsExecutor(t *testing.T) {
	base := storagetest.Open(t)
	storagetest.SeedProject(t, base, "p1")
	storagetest.SeedScan(t, base, "p1", "s1")
	store := lostLeaseStore{base}
	q := queue.New(store, queue.WithLeaseTTL(30*time.Millisecond))
	_, err := q.Enqueue(context.Background(), queue.JobSpec{ScanID: "s1", StageID: "st-s1", Capability: "resolve", InputKind: "resolve_names", Records: []any{model.ResolveName{Name: "a.example.com"}}})
	require.NoError(t, err)
	exec := &leaseProbeExecutor{started: make(chan struct{}), finished: make(chan struct{})}
	pool := worker.New(q, map[string]model.Executor{"resolve": exec}, func(context.Context, *model.Job) (model.EmitFunc, error) {
		return func(context.Context, asset.Finding) error { return nil }, nil
	}, worker.Config{Owner: "old-worker", PollInterval: 5 * time.Millisecond, LeaseTTL: 30 * time.Millisecond, HeartbeatEvery: 5 * time.Millisecond}, nil)

	runCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- pool.Run(runCtx) }()
	select {
	case <-exec.started:
	case <-time.After(10 * time.Second):
		t.Fatal("executor did not start")
	}
	select {
	case <-exec.finished:
	case <-time.After(5 * time.Second):
		t.Fatal("executor was not cancelled after lease loss")
	}
	require.ErrorIs(t, exec.contextErr, context.Canceled)
	cancel()
	require.NoError(t, <-done)
}
