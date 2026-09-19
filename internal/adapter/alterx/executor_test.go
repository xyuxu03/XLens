package alterx_test

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/adapter/alterx"
	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/event"
	"github.com/xyuxu/xlens/internal/core/task"
	"github.com/xyuxu/xlens/internal/storage/mem"
)

func TestExecutorEmitsOnlyVerified(t *testing.T) {
	gen := &capability.FakeGenerator{Candidates: []string{
		"dev.scanme.sh",
		"www.scanme.sh",
		"dead.scanme.sh",
		"random.scanme.sh",
	}}
	res := &capability.FakeResolver{
		Results: map[string]capability.ResolveResult{
			"dev.scanme.sh":    {IPs: []string{"1.1.1.1"}},
			"www.scanme.sh":    {IPs: []string{"2.2.2.2"}},
			"dead.scanme.sh":   {},
			"random.scanme.sh": {IPs: []string{"3.3.3.3"}, Wildcard: true},
		},
	}
	store := mem.New()
	graph := asset.NewGraph(store, slog.New(slog.DiscardHandler))
	engine := task.New(task.Config{}, store, graph, event.NewBus(), slog.New(slog.DiscardHandler))
	require.NoError(t, engine.Start(context.Background()))
	require.NoError(t, engine.Register(alterx.NewExecutor(gen, res)))

	tsk := &task.Task{ProjectID: "p1", Kind: "capability:alterx"}
	require.NoError(t, engine.SubmitTask(context.Background(), tsk, []*task.Job{
		{Capability: "alterx", Params: map[string]any{
			"domains":       []string{"www.scanme.sh", "api.scanme.sh"},
			"root":          "scanme.sh",
			"drop_wildcard": true,
		}},
	}))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, engine.Wait(ctx, tsk.ID))

	got, err := store.GetTask(context.Background(), tsk.ID)
	require.NoError(t, err)
	require.Equal(t, task.TaskCompleted, got.Status)

	subs, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p1", Types: []asset.Type{asset.TypeSubdomain}})
	require.NoError(t, err)
	require.Len(t, subs, 1)
	require.Equal(t, "dev.scanme.sh", subs[0].Value)
	require.Equal(t, "alterx", subs[0].Source)

	edges, neighbors, err := store.ListAssetEdges(context.Background(), subs[0].ID)
	require.NoError(t, err)
	require.Len(t, edges, 1)
	require.Equal(t, asset.RelSubdomainOf, edges[0].Relation)
	require.Len(t, neighbors, 2)
}

func TestExecutorBadParams(t *testing.T) {
	gen := &capability.FakeGenerator{}
	res := &capability.FakeResolver{}
	store := mem.New()
	engine := task.New(task.Config{}, store, nil, event.NewBus(), slog.New(slog.DiscardHandler))
	require.NoError(t, engine.Start(context.Background()))
	require.NoError(t, engine.Register(alterx.NewExecutor(gen, res)))

	for _, p := range []map[string]any{
		{},
		{"domains": []string{"x.scanme.sh"}},
		{"root": "scanme.sh"},
		{"domains": []string{"!!!"}, "root": "scanme.sh"},
	} {
		tsk := &task.Task{ProjectID: "p1", Kind: "capability:alterx"}
		require.NoError(t, engine.SubmitTask(context.Background(), tsk, []*task.Job{{Capability: "alterx", Params: p}}))
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		require.NoError(t, engine.Wait(ctx, tsk.ID))
		got, err := store.GetTask(context.Background(), tsk.ID)
		require.NoError(t, err)
		require.Equal(t, task.TaskFailed, got.Status)
	}
}
