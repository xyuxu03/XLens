package nuclei_test

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/adapter/nuclei"
	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/event"
	"github.com/xyuxu/xlens/internal/core/task"
	"github.com/xyuxu/xlens/internal/storage/mem"
)

type fakeScanner struct {
	results []capability.VulnResult
	err     error
}

func (f *fakeScanner) Scan(ctx context.Context, q capability.VulnScanQuery, emit func(capability.VulnResult) error) error {
	if f.err != nil {
		return f.err
	}
	for _, r := range f.results {
		if err := emit(r); err != nil {
			return err
		}
	}
	return nil
}

func TestExecutorVulnFindingsAndEdges(t *testing.T) {
	scanner := &fakeScanner{results: []capability.VulnResult{
		{
			TemplateID: "CVE-2024-1234", Name: "Test Vuln", Severity: "high",
			Tags: []string{"cve", "rce"}, Host: "https://www.scanme.sh", MatchedAt: "https://www.scanme.sh/",
			Type: "http", CURLCommand: "curl -X GET https://www.scanme.sh/",
		},
		{
			TemplateID: "bad", Severity: "info",
		},
		{
			TemplateID: "nohost-only", Severity: "info", Host: "",
		},
	}}
	store := mem.New()
	graph := asset.NewGraph(store, slog.New(slog.DiscardHandler))
	engine := task.New(task.Config{}, store, graph, event.NewBus(), slog.New(slog.DiscardHandler))
	require.NoError(t, engine.Start(context.Background()))
	require.NoError(t, engine.Register(nuclei.NewExecutor(scanner)))

	tsk := &task.Task{ProjectID: "p1", Kind: "capability:nuclei"}
	require.NoError(t, engine.SubmitTask(context.Background(), tsk, []*task.Job{
		{Capability: "nuclei", Params: map[string]any{"targets": []string{"https://www.scanme.sh"}}},
	}))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, engine.Wait(ctx, tsk.ID))

	got, err := store.GetTask(context.Background(), tsk.ID)
	require.NoError(t, err)
	require.Equal(t, task.TaskCompleted, got.Status)

	vulns, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p1", Types: []asset.Type{asset.TypeVulnerability}})
	require.NoError(t, err)
	require.Len(t, vulns, 1)
	require.Equal(t, "cve-2024-1234@https://www.scanme.sh/", vulns[0].Value)
	require.Equal(t, "high", vulns[0].Attrs["severity"])
	require.Equal(t, "nuclei", vulns[0].Source)

	edges, neighbors, err := store.ListAssetEdges(context.Background(), vulns[0].ID)
	require.NoError(t, err)
	require.Len(t, edges, 1)
	require.Equal(t, asset.RelHasVuln, edges[0].Relation)
	var hasURL bool
	for _, n := range neighbors {
		if n.Type == asset.TypeURL && n.Value == "https://www.scanme.sh/" {
			hasURL = true
		}
	}
	require.True(t, hasURL, "has_vuln edge must point to the URL asset")
}

func TestExecutorBadParams(t *testing.T) {
	scanner := &fakeScanner{}
	store := mem.New()
	engine := task.New(task.Config{}, store, nil, event.NewBus(), slog.New(slog.DiscardHandler))
	require.NoError(t, engine.Start(context.Background()))
	require.NoError(t, engine.Register(nuclei.NewExecutor(scanner)))

	for _, p := range []map[string]any{
		{},
		{"targets": []string{"  "}},
	} {
		tsk := &task.Task{ProjectID: "p1", Kind: "capability:nuclei"}
		require.NoError(t, engine.SubmitTask(context.Background(), tsk, []*task.Job{{Capability: "nuclei", Params: p}}))
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		require.NoError(t, engine.Wait(ctx, tsk.ID))
		got, err := store.GetTask(context.Background(), tsk.ID)
		require.NoError(t, err)
		require.Equal(t, task.TaskFailed, got.Status)
	}
}
