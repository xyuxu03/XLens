package dnsx_test

import (
	"context"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/adapter/dnsx"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/event"
	"github.com/xyuxu/xlens/internal/core/task"
	"github.com/xyuxu/xlens/internal/storage/mem"
)

func TestIntegrationDnsxResolve(t *testing.T) {
	if os.Getenv("XL_IT_NETWORK") == "" {
		t.Skip("set XL_IT_NETWORK=1 to run network integration tests")
	}
	adapter, err := dnsx.New(dnsx.Config{}, slog.New(slog.DiscardHandler))
	require.NoError(t, err)
	store := mem.New()
	graph := asset.NewGraph(store, slog.New(slog.DiscardHandler))
	engine := task.New(task.Config{}, store, graph, event.NewBus(), slog.New(slog.DiscardHandler))
	require.NoError(t, engine.Start(context.Background()))
	require.NoError(t, engine.Register(dnsx.NewExecutor(adapter)))

	tsk := &task.Task{ProjectID: "p-it", Kind: "capability:dnsx"}
	require.NoError(t, engine.SubmitTask(context.Background(), tsk, []*task.Job{
		{Capability: "dnsx", Params: map[string]any{
			"names": []string{"scanme.sh", "www.scanme.sh"}, "cdn_check": true,
		}},
	}))
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	require.NoError(t, engine.Wait(ctx, tsk.ID))

	got, err := store.GetTask(context.Background(), tsk.ID)
	require.NoError(t, err)
	require.Equal(t, task.TaskCompleted, got.Status)

	ips, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p-it", Types: []asset.Type{asset.TypeIP}})
	require.NoError(t, err)
	require.NotEmpty(t, ips)

	subs, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p-it", Types: []asset.Type{asset.TypeSubdomain}})
	require.NoError(t, err)
	require.NotEmpty(t, subs)

	ip := ips[0]
	edges, neighbors, err := store.ListAssetEdges(context.Background(), ip.ID)
	require.NoError(t, err)
	require.NotEmpty(t, edges)
	require.Equal(t, asset.RelResolvesTo, edges[0].Relation)
	require.NotEmpty(t, neighbors)
}
