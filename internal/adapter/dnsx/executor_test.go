package dnsx_test

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/adapter/dnsx"
	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/event"
	"github.com/xyuxu/xlens/internal/core/task"
	"github.com/xyuxu/xlens/internal/storage/mem"
)

func TestExecutorARecordsAndEdges(t *testing.T) {
	fake := &capability.FakeResolver{
		Results: map[string]capability.ResolveResult{
			"www.scanme.sh":   {IPs: []string{"1.2.3.4", "5.6.7.8"}, CNAME: ""},
			"alias.scanme.sh": {IPs: []string{"9.9.9.9"}, CNAME: "www.scanme.sh"},
		},
	}
	store := mem.New()
	bus := event.NewBus()
	graph := asset.NewGraph(store, slog.New(slog.DiscardHandler))
	engine := task.New(task.Config{}, store, graph, bus, slog.New(slog.DiscardHandler))
	require.NoError(t, engine.Start(context.Background()))
	require.NoError(t, engine.Register(dnsx.NewExecutor(fake)))

	tsk := &task.Task{ProjectID: "p1", Kind: "capability:dnsx"}
	require.NoError(t, engine.SubmitTask(context.Background(), tsk, []*task.Job{
		{Capability: "dnsx", Params: map[string]any{
			"names":     []string{"www.scanme.sh", "alias.scanme.sh", "not a domain"},
			"cdn_check": true,
		}},
	}))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, engine.Wait(ctx, tsk.ID))

	got, err := store.GetTask(context.Background(), tsk.ID)
	require.NoError(t, err)
	require.Equal(t, task.TaskCompleted, got.Status)

	ips, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p1", Types: []asset.Type{asset.TypeIP}})
	require.NoError(t, err)
	require.Len(t, ips, 3)

	for _, ip := range ips {
		edges, neighbors, err := store.ListAssetEdges(context.Background(), ip.ID)
		require.NoError(t, err)
		var resolveEdges int
		for _, e := range edges {
			if e.Relation == asset.RelResolvesTo {
				resolveEdges++
			}
		}
		require.Equal(t, 1, resolveEdges, ip.Value)
		for _, n := range neighbors {
			if n.Type == asset.TypeSubdomain {
				require.Contains(t, []string{"www.scanme.sh", "alias.scanme.sh"}, n.Value)
			}
		}
	}

	cnameSubs, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p1", Types: []asset.Type{asset.TypeSubdomain}})
	require.NoError(t, err)
	require.Len(t, cnameSubs, 2)
}

func TestExecutorPTR(t *testing.T) {
	fake := &capability.FakeResolver{
		Results: map[string]capability.ResolveResult{
			"8.8.8.8": {PTRs: []string{"dns.google"}},
		},
	}
	store := mem.New()
	graph := asset.NewGraph(store, slog.New(slog.DiscardHandler))
	engine := task.New(task.Config{}, store, graph, event.NewBus(), slog.New(slog.DiscardHandler))
	require.NoError(t, engine.Start(context.Background()))
	require.NoError(t, engine.Register(dnsx.NewExecutor(fake)))

	tsk := &task.Task{ProjectID: "p1", Kind: "capability:dnsx"}
	require.NoError(t, engine.SubmitTask(context.Background(), tsk, []*task.Job{
		{Capability: "dnsx", Params: map[string]any{"names": []string{"8.8.8.8"}, "types": []string{"PTR"}}},
	}))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, engine.Wait(ctx, tsk.ID))

	subs, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p1", Types: []asset.Type{asset.TypeSubdomain}})
	require.NoError(t, err)
	require.Len(t, subs, 1)
	require.Equal(t, "dns.google", subs[0].Value)

	edges, neighbors, err := store.ListAssetEdges(context.Background(), subs[0].ID)
	require.NoError(t, err)
	require.Len(t, edges, 1)
	require.Equal(t, asset.RelResolvesTo, edges[0].Relation)
	require.Len(t, neighbors, 2)
}

func TestExecutorBadParams(t *testing.T) {
	fake := &capability.FakeResolver{}
	store := mem.New()
	engine := task.New(task.Config{}, store, nil, event.NewBus(), slog.New(slog.DiscardHandler))
	require.NoError(t, engine.Start(context.Background()))
	require.NoError(t, engine.Register(dnsx.NewExecutor(fake)))

	for _, p := range []map[string]any{
		{},
		{"names": []string{"!!invalid"}},
	} {
		tsk := &task.Task{ProjectID: "p1", Kind: "capability:dnsx"}
		require.NoError(t, engine.SubmitTask(context.Background(), tsk, []*task.Job{{Capability: "dnsx", Params: p}}))
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		require.NoError(t, engine.Wait(ctx, tsk.ID))
		got, err := store.GetTask(context.Background(), tsk.ID)
		require.NoError(t, err)
		require.Equal(t, task.TaskFailed, got.Status)
	}
}
