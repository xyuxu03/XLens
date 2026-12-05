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

// TestMaterializeMalformedPolicyFailsStage: a materialization error must mark
// the stage failed instead of being returned to the next tick with the stage
// still Running (which settled it as Done and completed the scan).
func TestMaterializeMalformedPolicyFailsStage(t *testing.T) {
	store := storagetest.Open(t)
	ctx := context.Background()
	require.NoError(t, store.CreateProject(ctx, &asset.Project{ID: "p1", Name: "p1", CreatedAt: time.Now()}))
	require.NoError(t, store.CreateTargetSet(ctx, &model.TargetSet{ID: "ts1", ProjectID: "p1", Name: "ts1", CreatedAt: time.Now()},
		[]*model.Target{{
			ID: "t1", TargetSetID: "ts1", Seq: 1, Type: model.TargetDomain,
			Value: "example.com", State: model.TargetStatePending,
		}}))
	require.NoError(t, store.CreateScan(ctx, &model.Scan{
		ID: "s1", ProjectID: "p1", TargetSetID: "ts1", Pipeline: "test",
		Status: model.ScanRunning, CreatedAt: time.Now(),
	}))
	require.NoError(t, store.CreateStage(ctx, &model.Stage{
		ID: "st1", ScanID: "s1", Name: "resolve", Capability: "resolve", Status: model.StagePending,
		Inputs: []model.StageInput{{From: pipeline.TargetSetSource}},
		Policy: []byte(`{"retry":"not-a-number"}`), CreatedAt: time.Now(),
	}))

	sch := scheduler.New(store, queue.New(store), scheduler.Config{PollInterval: 5 * time.Millisecond}, nil)
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() { _ = sch.Run(runCtx) }()

	require.Eventually(t, func() bool {
		sc, err := store.GetScan(ctx, "s1")
		return err == nil && sc.Status.Terminal()
	}, 2*time.Second, 10*time.Millisecond)

	scan, err := store.GetScan(ctx, "s1")
	require.NoError(t, err)
	stage, err := store.GetStage(ctx, "st1")
	require.NoError(t, err)
	require.Equal(t, model.StageFailed, stage.Status)
	require.Equal(t, model.ScanFailed, scan.Status)
}
