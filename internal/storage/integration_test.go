package storage_test

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/task"
	"github.com/xyuxu/xlens/internal/storage"
)

func testDSN(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("XLENS_TEST_DSN")
	if dsn == "" {
		t.Skip("XLENS_TEST_DSN not set; start postgres and set it to run integration tests")
	}
	return dsn
}

func TestIntegrationRoundtrip(t *testing.T) {
	dsn := testDSN(t)
	ctx := context.Background()
	require.NoError(t, storage.Migrate(ctx, dsn))
	pool, err := storage.Connect(ctx, dsn)
	require.NoError(t, err)
	defer pool.Close()

	projects := storage.NewProjectRepo(pool)
	assets := storage.NewAssetRepo(pool)
	tasks := storage.NewTaskRepo(pool)

	pid := fmt.Sprintf("p-%d", time.Now().UnixNano())
	now := time.Now().UTC().Truncate(time.Microsecond)
	require.NoError(t, projects.CreateProject(ctx, &asset.Project{
		ID: pid, Name: fmt.Sprintf("it-%d", time.Now().UnixNano()),
		ScopeDomains: []string{"scanme.sh"}, ScopeCIDRs: []string{"10.0.0.0/8"}, CreatedAt: now,
	}))

	sub := &asset.Asset{
		ID: asset.ID(pid, asset.TypeSubdomain, "www.scanme.sh"), ProjectID: pid,
		Type: asset.TypeSubdomain, Value: "www.scanme.sh",
		Attrs: map[string]any{"ip": "1.2.3.4"}, Tags: []string{"passive"},
		Source: "subfinder", SourceTaskID: "t-1", FirstSeen: now, LastSeen: now,
	}
	require.NoError(t, assets.UpsertAsset(ctx, sub))

	sub.Attrs = map[string]any{"status": "ok"}
	sub.SourceTaskID = "t-2"
	require.NoError(t, assets.UpsertAsset(ctx, sub))

	got, err := assets.GetAsset(ctx, sub.ID)
	require.NoError(t, err)
	require.Equal(t, "www.scanme.sh", got.Value)
	require.Equal(t, "subfinder", got.Source)
	require.Equal(t, "t-2", got.SourceTaskID)
	require.Equal(t, "1.2.3.4", got.Attrs["ip"])
	require.Equal(t, "ok", got.Attrs["status"])
	require.ElementsMatch(t, []string{"passive"}, got.Tags)

	ip := &asset.Asset{
		ID: asset.ID(pid, asset.TypeIP, "1.2.3.4"), ProjectID: pid,
		Type: asset.TypeIP, Value: "1.2.3.4", FirstSeen: now, LastSeen: now,
	}
	require.NoError(t, assets.UpsertAsset(ctx, ip))
	edge := &asset.Edge{
		ID:        asset.EdgeID(pid, sub.ID, ip.ID, asset.RelResolvesTo),
		ProjectID: pid, SrcID: sub.ID, DstID: ip.ID, Relation: asset.RelResolvesTo,
		FirstSeen: now, LastSeen: now,
	}
	require.NoError(t, assets.UpsertEdge(ctx, edge))
	require.NoError(t, assets.RecordTaskFinding(ctx, "t-1", sub.ID))
	require.NoError(t, assets.RecordTaskFinding(ctx, "t-2", sub.ID))

	listed, err := assets.ListAssets(ctx, asset.AssetQuery{ProjectID: pid, Types: []asset.Type{asset.TypeSubdomain}})
	require.NoError(t, err)
	require.Len(t, listed, 1)

	taskScoped, err := assets.ListAssets(ctx, asset.AssetQuery{TaskID: "t-1"})
	require.NoError(t, err)
	require.Len(t, taskScoped, 1)

	edges, neighbors, err := assets.ListAssetEdges(ctx, sub.ID)
	require.NoError(t, err)
	require.Len(t, edges, 1)
	require.Len(t, neighbors, 2)

	tsk := &task.Task{
		ID: "t-1", ProjectID: pid, Kind: "capability:subfinder",
		Params: map[string]any{"domain": "scanme.sh"}, Status: task.TaskRunning,
		Progress: task.Progress{TotalJobs: 1, Findings: 3}, CreatedAt: now, StartedAt: now,
	}
	require.NoError(t, tasks.SaveTask(ctx, tsk))
	require.NoError(t, tasks.SaveJob(ctx, &task.Job{
		ID: "j-1", TaskID: "t-1", Capability: "subfinder", Status: task.JobRunning,
		Attempt: 1, MaxAttempts: 3, CreatedAt: now, StartedAt: now,
	}))

	loaded, err := tasks.GetTask(ctx, "t-1")
	require.NoError(t, err)
	require.Equal(t, task.TaskRunning, loaded.Status)
	require.Equal(t, 1, loaded.Progress.TotalJobs)
	require.Equal(t, 3, loaded.Progress.Findings)
	require.Equal(t, "scanme.sh", loaded.Params["domain"])

	actives, err := tasks.ListActiveTasks(ctx)
	require.NoError(t, err)
	require.Len(t, actives, 1)

	jobs, err := tasks.ListJobsByTask(ctx, "t-1")
	require.NoError(t, err)
	require.Len(t, jobs, 1)
	require.Equal(t, task.JobRunning, jobs[0].Status)
	require.Equal(t, 3, jobs[0].MaxAttempts)

	tsk.Status = task.TaskCompleted
	tsk.PartialOK = false
	tsk.FinishedAt = now
	require.NoError(t, tasks.SaveTask(ctx, tsk))
	loaded, err = tasks.GetTask(ctx, "t-1")
	require.NoError(t, err)
	require.Equal(t, task.TaskCompleted, loaded.Status)

	_, err = assets.GetAsset(ctx, "no-such")
	require.ErrorIs(t, err, task.ErrNotFound)
}
