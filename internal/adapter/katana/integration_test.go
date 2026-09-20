package katana_test

import (
	"context"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/adapter/katana"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/event"
	"github.com/xyuxu/xlens/internal/core/task"
	"github.com/xyuxu/xlens/internal/storage/mem"
)

func TestIntegrationKatanaCrawl(t *testing.T) {
	if os.Getenv("XL_IT_NETWORK") == "" {
		t.Skip("set XL_IT_NETWORK=1 to run network integration tests")
	}
	adapter := katana.New(katana.Config{DefaultDepth: 2, Timeout: 2 * time.Minute}, slog.New(slog.DiscardHandler))
	store := mem.New()
	graph := asset.NewGraph(store, slog.New(slog.DiscardHandler))
	engine := task.New(task.Config{DefaultTimeout: 3 * time.Minute}, store, graph, event.NewBus(), slog.New(slog.DiscardHandler))
	require.NoError(t, engine.Start(context.Background()))
	require.NoError(t, engine.Register(katana.NewExecutor(adapter)))

	tsk := &task.Task{ProjectID: "p-it", Kind: "capability:katana"}
	require.NoError(t, engine.SubmitTask(context.Background(), tsk, []*task.Job{
		{Capability: "katana", Params: map[string]any{"url": "https://scanme.sh", "depth": 2}},
	}))
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	require.NoError(t, engine.Wait(ctx, tsk.ID))

	got, err := store.GetTask(context.Background(), tsk.ID)
	require.NoError(t, err)
	require.Equal(t, task.TaskCompleted, got.Status)

	endpoints, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p-it", Types: []asset.Type{asset.TypeEndpoint}})
	require.NoError(t, err)
	require.NotEmpty(t, endpoints, "expected at least one crawled endpoint from scanme.sh")
	for _, e := range endpoints {
		edges, _, err := store.ListAssetEdges(context.Background(), e.ID)
		require.NoError(t, err)
		require.NotEmpty(t, edges, "endpoint %s must link to its URL via belongs_to", e.Value)
	}
}
