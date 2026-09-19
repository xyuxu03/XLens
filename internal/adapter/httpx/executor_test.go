package httpx_test

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/adapter/httpx"
	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/event"
	"github.com/xyuxu/xlens/internal/core/task"
	"github.com/xyuxu/xlens/internal/storage/mem"
)

type fakeProber struct {
	results map[string]capability.ProbeResult
}

func (f *fakeProber) Probe(ctx context.Context, q capability.ProbeQuery, emit func(capability.ProbeResult) error) error {
	for _, t := range q.Targets {
		if r, ok := f.results[t]; ok {
			if err := emit(r); err != nil {
				return err
			}
		}
	}
	return nil
}

func TestExecutorFindingsAndEdges(t *testing.T) {
	prober := &fakeProber{results: map[string]capability.ProbeResult{
		"www.scanme.sh": {
			URL: "https://www.scanme.sh/", Host: "www.scanme.sh", HostIP: "1.2.3.4",
			Scheme: "https", Port: "443", StatusCode: 200, Title: "ScanMe",
			WebServer: "nginx", Technologies: []string{"Nginx"},
			CDN: true, CDNName: "Cloudflare", JarmHash: "jarm1",
		},
		"dead.example.com": {URL: "", Host: "dead.example.com"},
	}}
	store := mem.New()
	graph := asset.NewGraph(store, slog.New(slog.DiscardHandler))
	engine := task.New(task.Config{}, store, graph, event.NewBus(), slog.New(slog.DiscardHandler))
	require.NoError(t, engine.Start(context.Background()))
	require.NoError(t, engine.Register(httpx.NewExecutor(prober)))

	tsk := &task.Task{ProjectID: "p1", Kind: "capability:httpx"}
	require.NoError(t, engine.SubmitTask(context.Background(), tsk, []*task.Job{
		{Capability: "httpx", Params: map[string]any{
			"targets": []string{"www.scanme.sh", "dead.example.com"}, "tech_detect": true,
		}},
	}))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, engine.Wait(ctx, tsk.ID))

	got, err := store.GetTask(context.Background(), tsk.ID)
	require.NoError(t, err)
	require.Equal(t, task.TaskCompleted, got.Status)

	urls, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p1", Types: []asset.Type{asset.TypeURL}})
	require.NoError(t, err)
	require.Len(t, urls, 1)
	require.Equal(t, "https://www.scanme.sh/", urls[0].Value)
	require.Equal(t, 200, urls[0].Attrs["status_code"])

	services, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p1", Types: []asset.Type{asset.TypeService}})
	require.NoError(t, err)
	require.Len(t, services, 1)
	require.Equal(t, "1.2.3.4/443/https", services[0].Value)

	techs, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p1", Types: []asset.Type{asset.TypeTechnology}})
	require.NoError(t, err)
	require.Len(t, techs, 1)
	require.Equal(t, "nginx", techs[0].Value)
	techEdges, _, err := store.ListAssetEdges(context.Background(), techs[0].ID)
	require.NoError(t, err)
	require.Len(t, techEdges, 1)
	require.Equal(t, asset.RelUsesTech, techEdges[0].Relation)

	cdns, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p1", Types: []asset.Type{asset.TypeCDN}})
	require.NoError(t, err)
	require.Len(t, cdns, 1)
	require.Equal(t, "cloudflare", cdns[0].Value)
	cdnEdges, _, err := store.ListAssetEdges(context.Background(), cdns[0].ID)
	require.NoError(t, err)
	require.Len(t, cdnEdges, 1)
	require.Equal(t, asset.RelProtectedBy, cdnEdges[0].Relation)

	urlEdges, neighbors, err := store.ListAssetEdges(context.Background(), urls[0].ID)
	require.NoError(t, err)
	require.NotEmpty(t, urlEdges)
	var servedBy bool
	for _, e := range urlEdges {
		if e.Relation == asset.RelServedBy {
			servedBy = true
		}
	}
	require.True(t, servedBy)
	require.NotEmpty(t, neighbors)
}

func TestExecutorBadParams(t *testing.T) {
	prober := &fakeProber{}
	store := mem.New()
	engine := task.New(task.Config{}, store, nil, event.NewBus(), slog.New(slog.DiscardHandler))
	require.NoError(t, engine.Start(context.Background()))
	require.NoError(t, engine.Register(httpx.NewExecutor(prober)))

	for _, p := range []map[string]any{
		{},
		{"targets": []string{"   "}},
	} {
		tsk := &task.Task{ProjectID: "p1", Kind: "capability:httpx"}
		require.NoError(t, engine.SubmitTask(context.Background(), tsk, []*task.Job{{Capability: "httpx", Params: p}}))
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		require.NoError(t, engine.Wait(ctx, tsk.ID))
		got, err := store.GetTask(context.Background(), tsk.ID)
		require.NoError(t, err)
		require.Equal(t, task.TaskFailed, got.Status)
	}
}
