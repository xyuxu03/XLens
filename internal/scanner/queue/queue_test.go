package queue

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// seedScan creates a running scan so jobs referencing it are leasable
// (leases only serve scans in pending/running, mirroring the PG join).

func TestCapabilityAttemptBudgetIsUsedWhenStageHasNoOverride(t *testing.T) {
	q := New(func() *storage.Store {
		s := storagetest.Open(t)
		storagetest.SeedProject(t, s, "p1")
		storagetest.SeedScan(t, s, "p1", "s1")
		return s
	}(), WithCapabilityMaxAttempts(map[string]int{"resolve": 7}))
	created, err := q.Enqueue(context.Background(), JobSpec{
		ScanID: "s1", StageID: "st-s1", Capability: "resolve", InputKind: "resolve_names",
		Records: []any{model.ResolveName{Name: "a.example.com"}},
	})
	require.NoError(t, err)
	require.True(t, created)
	job, err := q.Lease(context.Background(), "resolve", "worker")
	require.NoError(t, err)
	require.Equal(t, 7, job.MaxAttempts)
}

func TestEnqueueIsIdempotentAndOrderIndependent(t *testing.T) {
	q := New(func() *storage.Store {
		s := storagetest.Open(t)
		storagetest.SeedProject(t, s, "p1")
		storagetest.SeedScan(t, s, "p1", "s1")
		if err := s.CreateStage(context.Background(), &model.Stage{
			ID: "stage2", ScanID: "s1", Name: "stage2", Capability: "resolve",
			Status: model.StageRunning, CreatedAt: time.Now(),
		}); err != nil {
			t.Fatal(err)
		}
		return s
	}())
	ctx := context.Background()
	spec := JobSpec{
		ScanID: "s1", StageID: "st-s1", Capability: "resolve", InputKind: "resolve_names",
		Records: []any{model.ResolveName{Name: "a.example.com"}, model.ResolveName{Name: "b.example.com"}},
	}
	created, err := q.Enqueue(ctx, spec)
	require.NoError(t, err)
	require.True(t, created)

	// Same records in different order dedupe to the same key.
	spec.Records = []any{model.ResolveName{Name: "b.example.com"}, model.ResolveName{Name: "a.example.com"}}
	created, err = q.Enqueue(ctx, spec)
	require.NoError(t, err)
	require.False(t, created, "same inputs must not be enqueued twice")

	// Different stage is a different job.
	spec.StageID = "stage2"
	created, err = q.Enqueue(ctx, spec)
	require.NoError(t, err)
	require.True(t, created)
}

func TestEnqueueBatchDedupesAndResolvesAttempts(t *testing.T) {
	store := storagetest.Open(t)
	storagetest.SeedProject(t, store, "p1")
	storagetest.SeedScan(t, store, "p1", "s1")
	q := New(store, WithCapabilityMaxAttempts(map[string]int{"resolve": 5}))
	ctx := context.Background()
	specs := []JobSpec{
		{ScanID: "s1", StageID: "st-s1", Capability: "resolve", InputKind: "resolve_names",
			Records: []any{model.ResolveName{Name: "a.example.com"}}},
		{ScanID: "s1", StageID: "st-s1", Capability: "resolve", InputKind: "resolve_names",
			Records: []any{model.ResolveName{Name: "b.example.com"}}},
	}

	created, err := q.EnqueueBatch(ctx, specs)
	require.NoError(t, err)
	require.Equal(t, 2, created)

	// Replaying the same batch dedupes exactly like Enqueue.
	created, err = q.EnqueueBatch(ctx, specs)
	require.NoError(t, err)
	require.Zero(t, created)
	ok, err := q.Enqueue(ctx, specs[0])
	require.NoError(t, err)
	require.False(t, ok, "single and batch enqueue share the same dedup key")

	jobs, err := store.ListJobsByStage(ctx, "st-s1")
	require.NoError(t, err)
	require.Len(t, jobs, 2)
	for _, j := range jobs {
		require.Equal(t, 5, j.MaxAttempts, "capability max-attempt fallback must apply")
	}

	created, err = q.EnqueueBatch(ctx, nil)
	require.NoError(t, err)
	require.Zero(t, created, "empty batch is a no-op")
}

func TestEnqueueValidates(t *testing.T) {
	q := New(func() *storage.Store {
		s := storagetest.Open(t)
		storagetest.SeedProject(t, s, "p1")
		storagetest.SeedScan(t, s, "p1", "s1")
		return s
	}())
	_, err := q.Enqueue(context.Background(), JobSpec{Capability: "resolve", Records: []any{model.ResolveName{Name: "a"}}})
	require.Error(t, err)
	_, err = q.Enqueue(context.Background(), JobSpec{StageID: "s", Capability: "resolve"})
	require.Error(t, err)
}

func TestLeaseHeartbeatComplete(t *testing.T) {
	store := storagetest.Open(t)
	storagetest.SeedProject(t, store, "p1")
	storagetest.SeedScan(t, store, "p1", "s1")
	q := New(store)
	ctx := context.Background()
	_, err := q.Enqueue(ctx, JobSpec{ScanID: "s1", StageID: "st-s1", Capability: "port_scan", InputKind: "port_targets",
		Records: []any{model.PortTarget{Host: "10.0.0.0/24"}}})
	require.NoError(t, err)

	j, err := q.Lease(ctx, "port_scan", "worker1")
	require.NoError(t, err)
	require.Equal(t, model.JobLeased, j.Status)
	require.Equal(t, 1, j.Attempt)
	require.Equal(t, "worker1", j.LeaseOwner)

	// No other queued job.
	_, err = q.Lease(ctx, "port_scan", "worker2")
	require.ErrorIs(t, err, model.ErrNotFound)

	require.NoError(t, q.Heartbeat(ctx, j.ID, "worker1", j.LeaseToken))
	require.ErrorIs(t, q.Heartbeat(ctx, j.ID, "worker2", j.LeaseToken), model.ErrLeaseLost)

	require.NoError(t, q.Complete(ctx, j.ID, "worker1", j.LeaseToken))
	got, err := store.GetJob(ctx, j.ID)
	require.NoError(t, err)
	require.Equal(t, model.JobDone, got.Status)
}

func TestFailRetriesThenDead(t *testing.T) {
	store := storagetest.Open(t)
	storagetest.SeedProject(t, store, "p1")
	storagetest.SeedScan(t, store, "p1", "s1")
	q := New(store)
	ctx := context.Background()
	_, err := q.Enqueue(ctx, JobSpec{ScanID: "s1", StageID: "st-s1", Capability: "resolve", InputKind: "resolve_names",
		Records: []any{model.ResolveName{Name: "a.example.com"}}, MaxAttempts: 2})
	require.NoError(t, err)

	j, err := q.Lease(ctx, "resolve", "w")
	require.NoError(t, err)
	require.NoError(t, q.Fail(ctx, j.ID, "w", j.LeaseToken, "boom", true))
	// Requeued with attempt=1; lease again.
	j2, err := q.Lease(ctx, "resolve", "w")
	require.NoError(t, err)
	require.Equal(t, 2, j2.Attempt)
	// Fail again: attempts exhausted -> failed (not requeued).
	require.NoError(t, q.Fail(ctx, j2.ID, "w", j2.LeaseToken, "boom", true))
	_, err = q.Lease(ctx, "resolve", "w")
	require.ErrorIs(t, err, model.ErrNotFound)
}

func TestReapRequeuesExpiredLease(t *testing.T) {
	store := storagetest.Open(t)
	storagetest.SeedProject(t, store, "p1")
	storagetest.SeedScan(t, store, "p1", "s1")
	q := New(store, WithLeaseTTL(20*time.Millisecond))
	ctx := context.Background()
	_, err := q.Enqueue(ctx, JobSpec{ScanID: "s1", StageID: "st-s1", Capability: "resolve", InputKind: "resolve_names",
		Records: []any{model.ResolveName{Name: "a.example.com"}}})
	require.NoError(t, err)

	j, err := q.Lease(ctx, "resolve", "w")
	require.NoError(t, err)
	time.Sleep(40 * time.Millisecond)

	n, err := q.Reap(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, n)

	// The expired lease is requeued and leasable again.
	j2, err := q.Lease(ctx, "resolve", "w")
	require.NoError(t, err)
	require.Equal(t, j.ID, j2.ID)
}
