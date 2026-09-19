package subfinder_test

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/adapter/subfinder"
	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/event"
	"github.com/xyuxu/xlens/internal/core/task"
	"github.com/xyuxu/xlens/internal/storage/mem"
)

func TestExecutorHappyPath(t *testing.T) {
	fake := &capability.FakeSubdomainEnumerator{
		Results: []capability.Subdomain{
			{Host: "www.scanme.sh", Source: "crtsh"},
			{Host: "api.scanme.sh", Source: "hackertarget"},
			{Host: "www.scanme.sh", Source: "sonar"},
		},
	}
	store := mem.New()
	bus := event.NewBus()
	graph := asset.NewGraph(store, slog.New(slog.DiscardHandler))
	engine := task.New(task.Config{}, store, graph, bus, slog.New(slog.DiscardHandler))
	require.NoError(t, engine.Start(context.Background()))
	require.NoError(t, engine.Register(subfinder.NewExecutor(fake)))

	tsk := &task.Task{ProjectID: "p1", Kind: "capability:subfinder"}
	err := engine.SubmitTask(context.Background(), tsk, []*task.Job{
		{Capability: "subfinder", Params: map[string]any{"domain": "scanme.sh"}},
	})
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, engine.Wait(ctx, tsk.ID))

	got, err := store.GetTask(context.Background(), tsk.ID)
	require.NoError(t, err)
	require.Equal(t, task.TaskCompleted, got.Status)
	require.Equal(t, 3, got.Progress.Findings)

	domains, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p1", Types: []asset.Type{asset.TypeDomain}})
	require.NoError(t, err)
	require.Len(t, domains, 1)
	require.Equal(t, "scanme.sh", domains[0].Value)

	subs, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p1", Types: []asset.Type{asset.TypeSubdomain}})
	require.NoError(t, err)
	require.Len(t, subs, 2)

	for _, s := range subs {
		edges, neighbors, err := store.ListAssetEdges(context.Background(), s.ID)
		require.NoError(t, err)
		require.Len(t, edges, 1)
		require.Equal(t, asset.RelSubdomainOf, edges[0].Relation)
		require.Len(t, neighbors, 2)
	}
}

func TestExecutorBadParams(t *testing.T) {
	fake := &capability.FakeSubdomainEnumerator{}
	store := mem.New()
	engine := task.New(task.Config{}, store, nil, event.NewBus(), slog.New(slog.DiscardHandler))
	require.NoError(t, engine.Start(context.Background()))
	require.NoError(t, engine.Register(subfinder.NewExecutor(fake)))

	for _, p := range []map[string]any{
		{},
		{"domain": "not a domain"},
	} {
		tsk := &task.Task{ProjectID: "p1", Kind: "capability:subfinder"}
		err := engine.SubmitTask(context.Background(), tsk, []*task.Job{{Capability: "subfinder", Params: p}})
		require.NoError(t, err)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		require.NoError(t, engine.Wait(ctx, tsk.ID))
		got, err := store.GetTask(context.Background(), tsk.ID)
		require.NoError(t, err)
		require.Equal(t, task.TaskFailed, got.Status)
	}
}

func TestExecutorPropagatesEnumError(t *testing.T) {
	fake := &capability.FakeSubdomainEnumerator{Err: context.DeadlineExceeded}
	store := mem.New()
	engine := task.New(task.Config{DefaultMaxAttempts: 1}, store, nil, event.NewBus(), slog.New(slog.DiscardHandler))
	require.NoError(t, engine.Start(context.Background()))
	require.NoError(t, engine.Register(subfinder.NewExecutor(fake)))

	tsk := &task.Task{ProjectID: "p1", Kind: "capability:subfinder"}
	require.NoError(t, engine.SubmitTask(context.Background(), tsk, []*task.Job{
		{Capability: "subfinder", Params: map[string]any{"domain": "scanme.sh"}},
	}))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, engine.Wait(ctx, tsk.ID))
	got, err := store.GetTask(context.Background(), tsk.ID)
	require.NoError(t, err)
	require.Equal(t, task.TaskFailed, got.Status)
}
