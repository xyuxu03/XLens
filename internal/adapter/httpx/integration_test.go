package httpx_test

import (
	"context"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/adapter/httpx"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/event"
	"github.com/xyuxu/xlens/internal/core/task"
	"github.com/xyuxu/xlens/internal/storage/mem"
)

func TestIntegrationHttpxProbe(t *testing.T) {
	if os.Getenv("XL_IT_NETWORK") == "" {
		t.Skip("set XL_IT_NETWORK=1 to run network integration tests")
	}
	adapter := httpx.New(httpx.Config{}, slog.New(slog.DiscardHandler))
	store := mem.New()
	graph := asset.NewGraph(store, slog.New(slog.DiscardHandler))
	engine := task.New(task.Config{}, store, graph, event.NewBus(), slog.New(slog.DiscardHandler))
	require.NoError(t, engine.Start(context.Background()))
	require.NoError(t, engine.Register(httpx.NewExecutor(adapter)))

	tsk := &task.Task{ProjectID: "p-it", Kind: "capability:httpx"}
	require.NoError(t, engine.SubmitTask(context.Background(), tsk, []*task.Job{
		{Capability: "httpx", Params: map[string]any{
			"targets": []string{"scanme.sh"}, "tech_detect": true,
		}},
	}))
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	require.NoError(t, engine.Wait(ctx, tsk.ID))

	got, err := store.GetTask(context.Background(), tsk.ID)
	require.NoError(t, err)
	require.Equal(t, task.TaskCompleted, got.Status)

	urls, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p-it", Types: []asset.Type{asset.TypeURL}})
	require.NoError(t, err)
	require.NotEmpty(t, urls)
}
