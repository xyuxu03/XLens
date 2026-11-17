package scheduler_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/pipeline"
	"github.com/xyuxu/xlens/internal/scanner/queue"
	"github.com/xyuxu/xlens/internal/scanner/scheduler"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

func TestDeadJobFailsStageAndScan(t *testing.T) {
	store := storagetest.Open(t)
	ctx := context.Background()
	require.NoError(t, store.CreateProject(ctx, &asset.Project{ID: "p1", Name: "p1", CreatedAt: time.Now()}))
	require.NoError(t, store.CreateTargetSet(ctx, &model.TargetSet{ID: "ts1", ProjectID: "p1", Name: "ts1", CreatedAt: time.Now()}, nil))
	require.NoError(t, store.CreateScan(ctx, &model.Scan{ID: "s1", ProjectID: "p1", TargetSetID: "ts1", Pipeline: "test", Status: model.ScanRunning, CreatedAt: time.Now()}))
	require.NoError(t, store.CreateStage(ctx, &model.Stage{ID: "st1", ScanID: "s1", Name: "resolve", Capability: "resolve", Status: model.StageRunning, CreatedAt: time.Now()}))
	created, err := store.EnqueueJob(ctx, &model.Job{ID: "j1", ScanID: "s1", StageID: "st1", Capability: "resolve", Status: model.JobDead, Attempt: 3, MaxAttempts: 3, CreatedAt: time.Now()})
	require.NoError(t, err)
	require.True(t, created)

	sch := scheduler.New(store, queue.New(store), scheduler.Config{PollInterval: 5 * time.Millisecond}, nil)
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() { _ = sch.Run(runCtx) }()
	require.Eventually(t, func() bool {
		scan, err := store.GetScan(ctx, "s1")
		return err == nil && scan.Status.Terminal()
	}, 2*time.Second, 10*time.Millisecond)
	scan, err := store.GetScan(ctx, "s1")
	require.NoError(t, err)
	stage, err := store.GetStage(ctx, "st1")
	require.NoError(t, err)
	require.Equal(t, model.StageFailed, stage.Status)
	require.Equal(t, model.ScanFailed, scan.Status)
	require.Equal(t, 1, scan.Progress.Dead)
	targets, err := store.ListTargets(ctx, "ts1", 0, 10)
	require.NoError(t, err)
	for _, target := range targets {
		require.Equal(t, model.TargetStateDone, target.State)
	}
}

func TestMaterializeUsesStageRetryBudget(t *testing.T) {
	for _, tc := range []struct {
		name     string
		policy   string
		expected int
	}{{"no retry", `{"retry":0}`, 1}, {"four retries", `{"retry":4}`, 5}} {
		t.Run(tc.name, func(t *testing.T) {
			store := storagetest.Open(t)
			ctx := context.Background()
			require.NoError(t, store.CreateProject(ctx, &asset.Project{ID: "p1", Name: "p1", CreatedAt: time.Now()}))
			target := &model.Target{ID: "t1", TargetSetID: "ts1", Seq: 1, Type: model.TargetDomain, Value: "example.com", State: model.TargetStatePending}
			require.NoError(t, store.CreateTargetSet(ctx, &model.TargetSet{ID: "ts1", ProjectID: "p1", Name: "ts1", CreatedAt: time.Now()}, []*model.Target{target}))
			require.NoError(t, store.CreateScan(ctx, &model.Scan{ID: "s1", ProjectID: "p1", TargetSetID: "ts1", Pipeline: "test", Status: model.ScanRunning, CreatedAt: time.Now()}))
			require.NoError(t, store.CreateStage(ctx, &model.Stage{
				ID: "st1", ScanID: "s1", Name: "resolve", Capability: "resolve", Status: model.StagePending,
				Inputs: []model.StageInput{{From: pipeline.TargetSetSource}}, Policy: []byte(tc.policy), CreatedAt: time.Now(),
			}))
			sch := scheduler.New(store, queue.New(store), scheduler.Config{PollInterval: 5 * time.Millisecond}, nil)
			runCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			go func() { _ = sch.Run(runCtx) }()
			require.Eventually(t, func() bool {
				jobs, err := store.ListJobsByStage(ctx, "st1")
				return err == nil && len(jobs) == 1
			}, 2*time.Second, 10*time.Millisecond)
			jobs, err := store.ListJobsByStage(ctx, "st1")
			require.NoError(t, err)
			require.Equal(t, tc.expected, jobs[0].MaxAttempts)
		})
	}
}

func TestAppendStageRejectsTerminalScan(t *testing.T) {
	store := storagetest.Open(t)
	ctx := context.Background()
	require.NoError(t, store.CreateProject(ctx, &asset.Project{ID: "p1", Name: "p1", CreatedAt: time.Now()}))
	require.NoError(t, store.CreateTargetSet(ctx, &model.TargetSet{ID: "ts1", ProjectID: "p1", Name: "ts1", CreatedAt: time.Now()}, nil))
	require.NoError(t, store.CreateScan(ctx, &model.Scan{ID: "s1", ProjectID: "p1", TargetSetID: "ts1", Pipeline: "test", Status: model.ScanCompleted, CreatedAt: time.Now()}))
	sch := scheduler.New(store, queue.New(store), scheduler.Config{}, nil)
	err := sch.AppendStage(ctx, "s1", &model.Stage{Name: "late", Capability: "resolve"})
	require.ErrorIs(t, err, model.ErrInvalidState)
}
