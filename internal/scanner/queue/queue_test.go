package queue

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/storage/mem"
)

// seedScan creates a running scan so jobs referencing it are leasable
// (leases only serve scans in pending/running, mirroring the PG join).
func seedScan(t *testing.T, store *mem.Store) {
	t.Helper()
	err := store.CreateScan(context.Background(), &model.Scan{
		ID: "s1", ProjectID: "p1", TargetSetID: "ts1", Pipeline: "test",
		Status: model.ScanRunning, CreatedAt: time.Now(),
	})
	require.NoError(t, err)
}

func TestEnqueueIsIdempotentAndOrderIndependent(t *testing.T) {
	q := New(mem.New())
	ctx := context.Background()
	spec := JobSpec{
		ScanID: "scan1", StageID: "stage1", Capability: "resolve", InputKind: "resolve_names",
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

func TestEnqueueValidates(t *testing.T) {
	q := New(mem.New())
	_, err := q.Enqueue(context.Background(), JobSpec{Capability: "resolve", Records: []any{model.ResolveName{Name: "a"}}})
	require.Error(t, err)
	_, err = q.Enqueue(context.Background(), JobSpec{StageID: "s", Capability: "resolve"})
	require.Error(t, err)
}

func TestLeaseHeartbeatComplete(t *testing.T) {
	store := mem.New()
	seedScan(t, store)
	q := New(store)
	ctx := context.Background()
	_, err := q.Enqueue(ctx, JobSpec{ScanID: "s1", StageID: "st1", Capability: "port_scan", InputKind: "port_targets",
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

	require.NoError(t, q.Heartbeat(ctx, j.ID, "worker1"))
	require.ErrorIs(t, q.Heartbeat(ctx, j.ID, "worker2"), model.ErrLeaseLost)

	require.NoError(t, q.Complete(ctx, j.ID, "worker1"))
	got, err := store.GetJob(ctx, j.ID)
	require.NoError(t, err)
	require.Equal(t, model.JobDone, got.Status)
}

func TestFailRetriesThenDead(t *testing.T) {
	store := mem.New()
	seedScan(t, store)
	q := New(store)
	ctx := context.Background()
	_, err := q.Enqueue(ctx, JobSpec{ScanID: "s1", StageID: "st1", Capability: "resolve", InputKind: "resolve_names",
		Records: []any{model.ResolveName{Name: "a.example.com"}}, MaxAttempts: 2})
	require.NoError(t, err)

	j, err := q.Lease(ctx, "resolve", "w")
	require.NoError(t, err)
	require.NoError(t, q.Fail(ctx, j.ID, "w", "boom", true))
	// Requeued with attempt=1; lease again.
	j2, err := q.Lease(ctx, "resolve", "w")
	require.NoError(t, err)
	require.Equal(t, 2, j2.Attempt)
	// Fail again: attempts exhausted -> failed (not requeued).
	require.NoError(t, q.Fail(ctx, j2.ID, "w", "boom", true))
	_, err = q.Lease(ctx, "resolve", "w")
	require.ErrorIs(t, err, model.ErrNotFound)
}

func TestReapRequeuesExpiredLease(t *testing.T) {
	store := mem.New()
	seedScan(t, store)
	q := New(store, WithLeaseTTL(20*time.Millisecond))
	ctx := context.Background()
	_, err := q.Enqueue(ctx, JobSpec{ScanID: "s1", StageID: "st1", Capability: "resolve", InputKind: "resolve_names",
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
