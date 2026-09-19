package naabu_test

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/adapter/naabu"
	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/event"
	"github.com/xyuxu/xlens/internal/core/task"
	"github.com/xyuxu/xlens/internal/storage/mem"
)

type fakeScanner struct {
	results map[string][]capability.PortResult
}

func (f *fakeScanner) Scan(ctx context.Context, q capability.PortScanQuery, emit func(capability.PortResult) error) error {
	for _, t := range q.Targets {
		for _, r := range f.results[t] {
			if err := emit(r); err != nil {
				return err
			}
		}
	}
	return nil
}

func TestExecutorPortFindingsAndEdges(t *testing.T) {
	scanner := &fakeScanner{results: map[string][]capability.PortResult{
		"scanme.sh": {
			{IP: "1.2.3.4", Port: 443, Proto: "tcp", TLS: true},
			{IP: "1.2.3.4", Port: 80, Proto: "tcp"},
		},
	}}
	store := mem.New()
	graph := asset.NewGraph(store, slog.New(slog.DiscardHandler))
	engine := task.New(task.Config{}, store, graph, event.NewBus(), slog.New(slog.DiscardHandler))
	require.NoError(t, engine.Start(context.Background()))
	require.NoError(t, engine.Register(naabu.NewExecutor(scanner)))

	tsk := &task.Task{ProjectID: "p1", Kind: "capability:naabu"}
	require.NoError(t, engine.SubmitTask(context.Background(), tsk, []*task.Job{
		{Capability: "naabu", Params: map[string]any{"targets": []string{"scanme.sh"}, "ports": "80,443"}},
	}))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, engine.Wait(ctx, tsk.ID))

	got, err := store.GetTask(context.Background(), tsk.ID)
	require.NoError(t, err)
	require.Equal(t, task.TaskCompleted, got.Status)

	ports, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p1", Types: []asset.Type{asset.TypePort}})
	require.NoError(t, err)
	require.Len(t, ports, 2)
	values := map[string]bool{}
	for _, p := range ports {
		values[p.Value] = true
	}
	require.True(t, values["1.2.3.4/443/tcp"])
	require.True(t, values["1.2.3.4/80/tcp"])

	for _, p := range ports {
		edges, neighbors, err := store.ListAssetEdges(context.Background(), p.ID)
		require.NoError(t, err)
		require.Len(t, edges, 1)
		require.Equal(t, asset.RelBindsOn, edges[0].Relation)
		require.Len(t, neighbors, 2)
		ipNeighbor := false
		for _, n := range neighbors {
			if n.Type == asset.TypeIP && n.Value == "1.2.3.4" {
				ipNeighbor = true
			}
		}
		require.True(t, ipNeighbor)
	}
}

func TestExecutorBadParams(t *testing.T) {
	scanner := &fakeScanner{}
	store := mem.New()
	engine := task.New(task.Config{}, store, nil, event.NewBus(), slog.New(slog.DiscardHandler))
	require.NoError(t, engine.Start(context.Background()))
	require.NoError(t, engine.Register(naabu.NewExecutor(scanner)))

	for _, p := range []map[string]any{
		{},
		{"targets": []string{"!!!"}},
	} {
		tsk := &task.Task{ProjectID: "p1", Kind: "capability:naabu"}
		require.NoError(t, engine.SubmitTask(context.Background(), tsk, []*task.Job{{Capability: "naabu", Params: p}}))
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		require.NoError(t, engine.Wait(ctx, tsk.ID))
		got, err := store.GetTask(context.Background(), tsk.ID)
		require.NoError(t, err)
		require.Equal(t, task.TaskFailed, got.Status)
	}
}
