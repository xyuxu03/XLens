package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/task"
	"github.com/xyuxu/xlens/internal/service"
	"github.com/xyuxu/xlens/internal/testenv"
)

func TestCreateProjectScope(t *testing.T) {
	svc, _, _ := testenv.New(t)
	ctx := context.Background()

	_, err := svc.CreateProject(ctx, "p", []string{"scanme.sh"}, []string{"10.0.0.0/8"})
	require.NoError(t, err)
	_, err = svc.CreateProject(ctx, "bad", []string{"not a domain"}, nil)
	require.Error(t, err)
}

func TestCreateTaskScopeEnforcement(t *testing.T) {
	svc, _, _ := testenv.New(t)
	ctx := context.Background()
	p := testenv.NewProject(t, svc)

	_, err := svc.CreateTask(ctx, service.CreateTaskRequest{
		ProjectID: p.ID, Recipe: "passive_recon", Params: map[string]any{"domain": "evil.com"},
	})
	require.ErrorIs(t, err, service.ErrOutOfScope)

	_, err = svc.CreateTask(ctx, service.CreateTaskRequest{
		ProjectID: p.ID, Capability: "dnsx",
		Params: map[string]any{"names": []string{"www.scanme.sh", "evil.example.com"}},
	})
	require.ErrorIs(t, err, service.ErrOutOfScope)

	_, err = svc.CreateTask(ctx, service.CreateTaskRequest{
		ProjectID: p.ID, Capability: "subfinder", Params: map[string]any{"domain": "scanme.sh"},
	})
	require.NoError(t, err)

	_, err = svc.CreateTask(ctx, service.CreateTaskRequest{
		ProjectID: p.ID, Capability: "nope", Params: map[string]any{},
	})
	require.ErrorIs(t, err, service.ErrBadRequest)

	_, err = svc.CreateTask(ctx, service.CreateTaskRequest{
		ProjectID: p.ID, Recipe: "no-such", Params: map[string]any{},
	})
	require.ErrorIs(t, err, service.ErrBadRequest)
}

func TestTaskLifecycleAndResults(t *testing.T) {
	svc, engine, _ := testenv.New(t)
	ctx := context.Background()
	p := testenv.NewProject(t, svc)

	t1, err := svc.CreateTask(ctx, service.CreateTaskRequest{
		ProjectID: p.ID, Capability: "dnsx",
		Params:  map[string]any{"names": []string{"www.scanme.sh"}},
		WaitSec: 5,
	})
	require.NoError(t, err)
	require.NoError(t, engine.Wait(ctx, t1.ID))
	got, err := svc.GetTask(ctx, t1.ID)
	require.NoError(t, err)
	require.Equal(t, task.TaskCompleted, got.Status)

	results, err := svc.TaskResults(ctx, t1.ID)
	require.NoError(t, err)
	require.NotEmpty(t, results)

	assets, err := svc.QueryAssets(ctx, asset.AssetQuery{ProjectID: p.ID, Types: []asset.Type{asset.TypeSubdomain}})
	require.NoError(t, err)
	require.NotEmpty(t, assets)

	a, err := svc.GetAsset(ctx, assets[0].ID)
	require.NoError(t, err)
	require.Equal(t, asset.TypeSubdomain, a.Type)

	edges, neighbors, err := svc.AssetGraph(ctx, a.ID)
	require.NoError(t, err)
	require.Empty(t, edges)
	require.Empty(t, neighbors)

	tasks, err := svc.ListTasks(ctx, p.ID)
	require.NoError(t, err)
	require.NotEmpty(t, tasks)
}

func TestCancelTask(t *testing.T) {
	svc, engine, _ := testenv.New(t)
	ctx := context.Background()
	p := testenv.NewProject(t, svc)

	release := make(chan struct{})
	require.NoError(t, engine.Register(&testenv.Exec{Name: "blocker", Fn: func(ctx context.Context, job *task.Job, emit task.EmitFunc) error {
		select {
		case <-release:
		case <-ctx.Done():
		}
		return nil
	}}))

	t1, err := svc.CreateTask(ctx, service.CreateTaskRequest{
		ProjectID: p.ID, Capability: "blocker", Params: map[string]any{"names": []string{"www.scanme.sh"}},
	})
	require.NoError(t, err)

	cancelled, err := svc.CancelTask(ctx, t1.ID)
	require.NoError(t, err)
	require.Contains(t, []task.TaskStatus{task.TaskCancelling, task.TaskCancelled}, cancelled.Status)
	require.NoError(t, engine.Wait(ctx, t1.ID))
	got, err := svc.GetTask(ctx, t1.ID)
	require.NoError(t, err)
	require.Equal(t, task.TaskCancelled, got.Status)
	close(release)

	_, err = svc.CancelTask(ctx, "no-such")
	require.ErrorIs(t, err, service.ErrNotFound)
	_, err = svc.GetTask(ctx, "no-such")
	require.ErrorIs(t, err, service.ErrNotFound)
}

func TestRecipePassiveRecon(t *testing.T) {
	svc, engine, _ := testenv.New(t)
	ctx := context.Background()
	p := testenv.NewProject(t, svc)

	t1, err := svc.CreateTask(ctx, service.CreateTaskRequest{
		ProjectID: p.ID, Recipe: "passive_recon",
		Params:  map[string]any{"domain": "scanme.sh"},
		WaitSec: 5,
	})
	require.NoError(t, err)
	require.NoError(t, engine.Wait(ctx, t1.ID))
	got, err := svc.GetTask(ctx, t1.ID)
	require.NoError(t, err)
	require.Equal(t, task.TaskCompleted, got.Status)
	require.Equal(t, 3, got.Progress.TotalJobs, "2 initial + 1 feedback (subdomain->httpx)")

	assets, err := svc.QueryAssets(ctx, asset.AssetQuery{ProjectID: p.ID, Types: []asset.Type{asset.TypeSubdomain}})
	require.NoError(t, err)
	require.NotEmpty(t, assets)
}

var _ = time.Second

func TestVulnScanAndWebCrawlRecipes(t *testing.T) {
	svc, engine, _ := testenv.New(t)
	ctx := context.Background()
	p := testenv.NewProject(t, svc)

	_, err := svc.CreateTask(ctx, service.CreateTaskRequest{
		ProjectID: p.ID, Recipe: "vuln_scan",
		Params: map[string]any{"targets": []string{"evil.com"}},
	})
	require.ErrorIs(t, err, service.ErrOutOfScope)

	_, err = svc.CreateTask(ctx, service.CreateTaskRequest{
		ProjectID: p.ID, Recipe: "web_crawl",
		Params: map[string]any{"url": "https://evil.com/"},
	})
	require.ErrorIs(t, err, service.ErrOutOfScope)

	t1, err := svc.CreateTask(ctx, service.CreateTaskRequest{
		ProjectID: p.ID, Recipe: "web_crawl",
		Params:  map[string]any{"url": "https://www.scanme.sh/", "depth": 2},
		WaitSec: 5,
	})
	require.NoError(t, err)
	require.NoError(t, engine.Wait(ctx, t1.ID))
	got, err := svc.GetTask(ctx, t1.ID)
	require.NoError(t, err)
	require.Equal(t, task.TaskCompleted, got.Status)
	require.Equal(t, "recipe:web_crawl", got.Kind)

	t2, err := svc.CreateTask(ctx, service.CreateTaskRequest{
		ProjectID: p.ID, Recipe: "vuln_scan",
		Params:  map[string]any{"targets": []string{"https://www.scanme.sh"}},
		WaitSec: 5,
	})
	require.NoError(t, err)
	require.NoError(t, engine.Wait(ctx, t2.ID))
	got, err = svc.GetTask(ctx, t2.ID)
	require.NoError(t, err)
	require.Equal(t, task.TaskCompleted, got.Status)
	require.Equal(t, "recipe:vuln_scan", got.Kind)
}
