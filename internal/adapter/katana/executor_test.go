package katana_test

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/adapter/katana"
	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/event"
	"github.com/xyuxu/xlens/internal/core/task"
	"github.com/xyuxu/xlens/internal/storage/mem"
)

type fakeCrawler struct {
	results []capability.CrawlResult
}

func (f *fakeCrawler) Crawl(ctx context.Context, q capability.CrawlQuery, emit func(capability.CrawlResult) error) error {
	for _, r := range f.results {
		if err := emit(r); err != nil {
			return err
		}
	}
	return nil
}

func TestExecutorEndpointFindingsAndEdges(t *testing.T) {
	crawler := &fakeCrawler{results: []capability.CrawlResult{
		{URL: "https://www.scanme.sh/", Method: "GET", Source: "JS", Tag: "a", StatusCode: 200, Technologies: []string{"Nginx"}},
		{URL: "https://www.scanme.sh/admin", Method: "POST", Source: "form", StatusCode: 401},
		{URL: "not a url", Method: "GET"},
	}}
	store := mem.New()
	graph := asset.NewGraph(store, slog.New(slog.DiscardHandler))
	engine := task.New(task.Config{}, store, graph, event.NewBus(), slog.New(slog.DiscardHandler))
	require.NoError(t, engine.Start(context.Background()))
	require.NoError(t, engine.Register(katana.NewExecutor(crawler)))

	tsk := &task.Task{ProjectID: "p1", Kind: "capability:katana"}
	require.NoError(t, engine.SubmitTask(context.Background(), tsk, []*task.Job{
		{Capability: "katana", Params: map[string]any{"url": "https://www.scanme.sh", "depth": 2}},
	}))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, engine.Wait(ctx, tsk.ID))

	got, err := store.GetTask(context.Background(), tsk.ID)
	require.NoError(t, err)
	require.Equal(t, task.TaskCompleted, got.Status)

	endpoints, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p1", Types: []asset.Type{asset.TypeEndpoint}})
	require.NoError(t, err)
	require.Len(t, endpoints, 2)
	values := map[string]bool{}
	for _, e := range endpoints {
		values[e.Value] = true
		edges, neighbors, err := store.ListAssetEdges(context.Background(), e.ID)
		require.NoError(t, err)
		require.Len(t, edges, 1)
		require.Equal(t, asset.RelBelongsTo, edges[0].Relation)
		require.NotEmpty(t, neighbors)
	}
	require.True(t, values["GET https://www.scanme.sh/"])
	require.True(t, values["POST https://www.scanme.sh/admin"])

	techs, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p1", Types: []asset.Type{asset.TypeTechnology}})
	require.NoError(t, err)
	require.Len(t, techs, 1)
	require.Equal(t, "nginx", techs[0].Value)
}

func TestExecutorBadParams(t *testing.T) {
	crawler := &fakeCrawler{}
	store := mem.New()
	engine := task.New(task.Config{}, store, nil, event.NewBus(), slog.New(slog.DiscardHandler))
	require.NoError(t, engine.Start(context.Background()))
	require.NoError(t, engine.Register(katana.NewExecutor(crawler)))

	for _, p := range []map[string]any{
		{},
		{"url": "not a url"},
	} {
		tsk := &task.Task{ProjectID: "p1", Kind: "capability:katana"}
		require.NoError(t, engine.SubmitTask(context.Background(), tsk, []*task.Job{{Capability: "katana", Params: p}}))
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		require.NoError(t, engine.Wait(ctx, tsk.ID))
		got, err := store.GetTask(context.Background(), tsk.ID)
		require.NoError(t, err)
		require.Equal(t, task.TaskFailed, got.Status)
	}
}
