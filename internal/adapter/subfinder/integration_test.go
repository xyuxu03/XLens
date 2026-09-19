package subfinder_test

import (
	"context"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/adapter/subfinder"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/event"
	"github.com/xyuxu/xlens/internal/core/task"
	"github.com/xyuxu/xlens/internal/storage/mem"
)

func TestIntegrationSubfinderEnumerate(t *testing.T) {
	if os.Getenv("XL_IT_NETWORK") == "" {
		t.Skip("set XL_IT_NETWORK=1 to run network integration tests")
	}
	adapter := subfinder.New(subfinder.Config{TimeoutSec: 30, MaxEnumMinutes: 3}, slog.New(slog.DiscardHandler))
	store := mem.New()
	graph := asset.NewGraph(store, slog.New(slog.DiscardHandler))
	engine := task.New(task.Config{}, store, graph, event.NewBus(), slog.New(slog.DiscardHandler))
	require.NoError(t, engine.Start(context.Background()))
	require.NoError(t, engine.Register(subfinder.NewExecutor(adapter)))

	tsk := &task.Task{ProjectID: "p-it", Kind: "capability:subfinder"}
	require.NoError(t, engine.SubmitTask(context.Background(), tsk, []*task.Job{
		{Capability: "subfinder", Params: map[string]any{"domain": "scanme.sh"}},
	}))
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	require.NoError(t, engine.Wait(ctx, tsk.ID))

	got, err := store.GetTask(context.Background(), tsk.ID)
	require.NoError(t, err)
	require.Equal(t, task.TaskCompleted, got.Status)

	subs, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p-it", Types: []asset.Type{asset.TypeSubdomain}})
	require.NoError(t, err)
	require.NotEmpty(t, subs, "expected at least one subdomain from scanme.sh")

	domains, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p-it", Types: []asset.Type{asset.TypeDomain}})
	require.NoError(t, err)
	require.Len(t, domains, 1)
	require.Equal(t, "scanme.sh", domains[0].Value)

	for _, s := range subs {
		if s.Value == "scanme.sh" {
			continue
		}
		edges, _, err := store.ListAssetEdges(context.Background(), s.ID)
		require.NoError(t, err)
		require.NotEmpty(t, edges)
		require.Equal(t, asset.RelSubdomainOf, edges[0].Relation)
	}
}
