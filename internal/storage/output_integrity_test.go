package storage_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

func TestStageOutputRetryIsIdempotentAndStaleProducerIsRejected(t *testing.T) {
	store := storagetest.Open(t)
	ctx := context.Background()
	storagetest.SeedProject(t, store, "p1")
	storagetest.SeedScan(t, store, "p1", "s1")
	require.NoError(t, store.CreateStage(ctx, &model.Stage{ID: "st1", ScanID: "s1", Name: "resolve", Capability: "resolve", Status: model.StageRunning, CreatedAt: time.Now()}))
	created, err := store.EnqueueJob(ctx, &model.Job{ID: "j1", ScanID: "s1", StageID: "st1", Capability: "resolve", InputKind: "resolve_names", Inputs: []byte(`[]`), DedupKey: "j1", MaxAttempts: 2, CreatedAt: time.Now()})
	require.NoError(t, err)
	require.True(t, created)
	job, err := store.LeaseJob(ctx, "resolve", "worker-a", time.Minute)
	require.NoError(t, err)
	require.NotEmpty(t, job.LeaseToken)
	require.NoError(t, store.MarkJobRunning(ctx, job.ID, "worker-a", job.LeaseToken))

	output := &model.StageOutput{
		StageID: "st1", ScanID: "s1", JobID: job.ID, Attempt: job.Attempt,
		ProducerSeq: 1, LeaseToken: job.LeaseToken, Record: []byte(`{"name":"a.example"}`), CreatedAt: time.Now(),
	}
	_, err = store.AppendStageOutputs(ctx, []*model.StageOutput{output})
	require.NoError(t, err)
	_, err = store.AppendStageOutputs(ctx, []*model.StageOutput{output})
	require.NoError(t, err, "replaying the same producer sequence is a harmless retry")
	rows, err := store.ListStageOutputs(ctx, "st1", 0, 10)
	require.NoError(t, err)
	require.Len(t, rows, 1)

	require.NoError(t, store.FailJob(ctx, job.ID, "worker-a", job.LeaseToken, "retry after output flush", true))
	secondAttempt, err := store.LeaseJob(ctx, "resolve", "worker-b", time.Minute)
	require.NoError(t, err)
	require.NotEqual(t, job.LeaseToken, secondAttempt.LeaseToken)
	replayed := *output
	replayed.Attempt = secondAttempt.Attempt
	replayed.LeaseToken = secondAttempt.LeaseToken
	_, err = store.AppendStageOutputs(ctx, []*model.StageOutput{&replayed})
	require.NoError(t, err)
	rows, err = store.ListStageOutputs(ctx, "st1", 0, 10)
	require.NoError(t, err)
	require.Len(t, rows, 1, "a new attempt must not duplicate an already acknowledged producer sequence")

	stale := *output
	stale.ProducerSeq = 2
	stale.LeaseToken = "stale-token"
	_, err = store.AppendStageOutputs(ctx, []*model.StageOutput{&stale})
	require.ErrorIs(t, err, model.ErrLeaseLost)
	rows, err = store.ListStageOutputs(ctx, "st1", 0, 10)
	require.NoError(t, err)
	require.Len(t, rows, 1)
}

func TestScanStatusCASRejectsStaleTransition(t *testing.T) {
	store := storagetest.Open(t)
	ctx := context.Background()
	storagetest.SeedProject(t, store, "p1")
	storagetest.SeedScan(t, store, "p1", "s1")
	updated, err := store.UpdateScanStatusIfCurrent(ctx, "s1", model.ScanPending, model.ScanCompleted, "")
	require.NoError(t, err)
	require.False(t, updated)
	updated, err = store.UpdateScanStatusIfCurrent(ctx, "s1", model.ScanRunning, model.ScanCancelling, "")
	require.NoError(t, err)
	require.True(t, updated)
	updated, err = store.UpdateScanStatusIfCurrent(ctx, "s1", model.ScanRunning, model.ScanCompleted, "")
	require.NoError(t, err)
	require.False(t, updated, "a stale running evaluation must not overwrite cancelling")
	scan, err := store.GetScan(ctx, "s1")
	require.NoError(t, err)
	require.Equal(t, model.ScanCancelling, scan.Status)
}

func TestSchedulerLeaseIsExclusiveAcrossProcesses(t *testing.T) {
	store := storagetest.Open(t)
	ctx := context.Background()
	storagetest.SeedProject(t, store, "p1")
	storagetest.SeedScan(t, store, "p1", "s1")
	acquired, err := store.AcquireScheduler(ctx, "s1", "process-a", "token-a", time.Minute)
	require.NoError(t, err)
	require.True(t, acquired)
	acquired, err = store.AcquireScheduler(ctx, "s1", "process-b", "token-b", time.Minute)
	require.NoError(t, err)
	require.False(t, acquired)
	require.NoError(t, store.ReleaseScheduler(ctx, "s1", "token-b"))
	acquired, err = store.AcquireScheduler(ctx, "s1", "process-b", "token-b", time.Minute)
	require.NoError(t, err)
	require.False(t, acquired, "a stale owner cannot release another process's lease")
	require.NoError(t, store.ReleaseScheduler(ctx, "s1", "token-a"))
	acquired, err = store.AcquireScheduler(ctx, "s1", "process-b", "token-b", time.Minute)
	require.NoError(t, err)
	require.True(t, acquired)
}
