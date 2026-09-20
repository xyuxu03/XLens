package nuclei_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/adapter/nuclei"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/event"
	"github.com/xyuxu/xlens/internal/core/task"
	"github.com/xyuxu/xlens/internal/storage/mem"
)

func TestNucleiEngineScanLocal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("hello xlens"))
	}))
	defer srv.Close()

	adapter := nuclei.New(nuclei.Config{
		TemplateDirs: []string{filepath.Join("testdata")},
		Severities:   "info,low,medium,high,critical",
	}, slog.New(slog.DiscardHandler))
	store := mem.New()
	graph := asset.NewGraph(store, slog.New(slog.DiscardHandler))
	engine := task.New(task.Config{DefaultTimeout: 3 * time.Minute}, store, graph, event.NewBus(), slog.New(slog.DiscardHandler))
	require.NoError(t, engine.Start(context.Background()))
	require.NoError(t, engine.Register(nuclei.NewExecutor(adapter)))

	tsk := &task.Task{ProjectID: "p-it", Kind: "capability:nuclei"}
	require.NoError(t, engine.SubmitTask(context.Background(), tsk, []*task.Job{
		{Capability: "nuclei", Params: map[string]any{
			"targets": []string{srv.URL},
			"tags":    []string{"xlens"},
		}},
	}))
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	require.NoError(t, engine.Wait(ctx, tsk.ID))

	got, err := store.GetTask(context.Background(), tsk.ID)
	require.NoError(t, err)
	require.Equal(t, task.TaskCompleted, got.Status)

	vulns, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p-it", Types: []asset.Type{asset.TypeVulnerability}})
	require.NoError(t, err)
	require.NotEmpty(t, vulns, "expected the xlens-it-probe template to match the test server")
	require.Contains(t, vulns[0].Value, "xlens-it-probe@")

	edges, _, err := store.ListAssetEdges(context.Background(), vulns[0].ID)
	require.NoError(t, err)
	require.NotEmpty(t, edges)
	require.Equal(t, asset.RelHasVuln, edges[0].Relation)
}
