package worker

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/queue"
	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// leaseCountingStore wraps a real store to count empty-lease attempts so the
// test can assert idle workers are not hammering PostgreSQL.
type leaseCountingStore struct {
	*storage.Store
	leases atomic.Int64
}

func (s *leaseCountingStore) LeaseJob(ctx context.Context, capability, owner string, ttl time.Duration) (*model.Job, error) {
	s.leases.Add(1)
	return s.Store.LeaseJob(ctx, capability, owner, ttl)
}

func TestIdleWorkersBlockWithoutPollingLease(t *testing.T) {
	base := storagetest.Open(t)
	seedWorkerScan(t, base)
	store := &leaseCountingStore{Store: base}
	q := queue.New(store, queue.WithLeaseTTL(time.Second), queue.WithMaxAttempts(3))

	exec := &fakeExec{capability: "resolve", run: func(ctx context.Context, _ *model.Job, _ model.EmitFunc) error {
		return nil
	}}
	emit, _ := collectEmit()
	pool := New(q, map[string]model.Executor{"resolve": exec}, emit, Config{
		Owner:                "w",
		Slots:                map[string]int{"resolve": 8},
		PollInterval:         10 * time.Millisecond,
		FallbackPollInterval: 10 * time.Second,
		LeaseTTL:             time.Second,
	}, nil)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- pool.Run(ctx) }()

	// Give all 8 slots time to do their one initial empty lease and park on
	// Watch. With the old fixed-interval loop this would be hundreds of leases.
	time.Sleep(250 * time.Millisecond)
	require.LessOrEqual(t, store.leases.Load(), int64(16),
		"idle workers must block instead of repeatedly leasing")

	// A new job must wake a parked worker immediately (well before the 10s
	// fallback poller), proving Watch/Wake works.
	seed(t, q, "resolve", []any{model.ResolveName{Name: "a.example.com"}})
	require.Eventually(t, func() bool {
		jobs, err := base.ListJobsByStage(context.Background(), "st1")
		if err != nil || len(jobs) != 1 {
			return false
		}
		return jobs[0].Status == model.JobDone
	}, 2*time.Second, 10*time.Millisecond)
	require.LessOrEqual(t, store.leases.Load(), int64(25),
		"waking one worker for one job must not produce a polling storm")

	cancel()
	require.NoError(t, <-done)
}

// TestFallbackPollRecoversMissedWake simulates a job inserted outside the
// queue instance (so no in-process Wake fires); the single pool fallback
// poller must still pick it up.
func TestFallbackPollRecoversMissedWake(t *testing.T) {
	base := storagetest.Open(t)
	seedWorkerScan(t, base)
	q := queue.New(base, queue.WithLeaseTTL(time.Second), queue.WithMaxAttempts(3))

	exec := &fakeExec{capability: "resolve", run: func(ctx context.Context, _ *model.Job, _ model.EmitFunc) error {
		return nil
	}}
	emit, _ := collectEmit()
	pool := New(q, map[string]model.Executor{"resolve": exec}, emit, Config{
		Owner:                "w",
		Slots:                map[string]int{"resolve": 1},
		PollInterval:         10 * time.Millisecond,
		FallbackPollInterval: 30 * time.Millisecond,
		LeaseTTL:             time.Second,
	}, nil)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- pool.Run(ctx) }()

	_, err := base.EnqueueJob(context.Background(), &model.Job{
		ID:          "direct-job",
		ScanID:      "s1",
		StageID:     "st1",
		Capability:  "resolve",
		InputKind:   "resolve_names",
		Inputs:      []byte(`[{"name":"a.example.com"}]`),
		DedupKey:    "direct-job-dedup",
		Status:      model.JobQueued,
		MaxAttempts: 1,
		CreatedAt:   time.Now(),
	})
	require.NoError(t, err)

	require.Eventually(t, func() bool {
		job, gerr := base.GetJob(context.Background(), "direct-job")
		return gerr == nil && job.Status == model.JobDone
	}, 2*time.Second, 10*time.Millisecond)

	cancel()
	require.NoError(t, <-done)
}

type idleProbeQueue struct {
	leases atomic.Int64
	done   chan struct{}
}

func (q *idleProbeQueue) Lease(context.Context, string, string) (*model.Job, error) {
	q.leases.Add(1)
	return nil, model.ErrNotFound
}
func (q *idleProbeQueue) MarkRunning(context.Context, string, string, string) error { return nil }
func (q *idleProbeQueue) Heartbeat(context.Context, string, string, string) error   { return nil }
func (q *idleProbeQueue) Complete(context.Context, string, string, string) error    { return nil }
func (q *idleProbeQueue) Fail(context.Context, string, string, string, string, bool) error {
	return nil
}

// Without WorkSignals support the worker must still back off exponentially
// from PollInterval up to MaxPollInterval instead of spinning.
func TestIdleBackoffWithoutSignals(t *testing.T) {
	q := &idleProbeQueue{}
	exec := &fakeExec{capability: "resolve", run: func(context.Context, *model.Job, model.EmitFunc) error {
		return nil
	}}
	emit, _ := collectEmit()
	pool := New(q, map[string]model.Executor{"resolve": exec}, emit, Config{
		Owner:           "w",
		Slots:           map[string]int{"resolve": 1},
		PollInterval:    10 * time.Millisecond,
		MaxPollInterval: 80 * time.Millisecond,
		LeaseTTL:        time.Second,
	}, nil)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- pool.Run(ctx) }()
	time.Sleep(200 * time.Millisecond)
	cancel()
	require.NoError(t, <-done)

	// 10ms + 20ms + 40ms + 80ms + 80ms ≈ 5 leases; fixed 10ms would be ~20.
	require.LessOrEqual(t, q.leases.Load(), int64(8),
		"idle backoff must grow instead of spinning at PollInterval")
}
