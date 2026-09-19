package tlsx_test

import (
	"context"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/adapter/tlsx"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/event"
	"github.com/xyuxu/xlens/internal/core/task"
	"github.com/xyuxu/xlens/internal/storage/mem"
)

func TestIntegrationTlsxInspect(t *testing.T) {
	if os.Getenv("XL_IT_NETWORK") == "" {
		t.Skip("set XL_IT_NETWORK=1 to run network integration tests")
	}
	adapter, err := tlsx.New(tlsx.Config{}, slog.New(slog.DiscardHandler))
	require.NoError(t, err)
	store := mem.New()
	graph := asset.NewGraph(store, slog.New(slog.DiscardHandler))
	engine := task.New(task.Config{}, store, graph, event.NewBus(), slog.New(slog.DiscardHandler))
	require.NoError(t, engine.Start(context.Background()))
	require.NoError(t, engine.Register(tlsx.NewExecutor(adapter)))

	tsk := &task.Task{ProjectID: "p-it", Kind: "capability:tlsx"}
	require.NoError(t, engine.SubmitTask(context.Background(), tsk, []*task.Job{
		{Capability: "tlsx", Params: map[string]any{"hosts": []string{"scanme.sh:443"}}},
	}))
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	require.NoError(t, engine.Wait(ctx, tsk.ID))

	got, err := store.GetTask(context.Background(), tsk.ID)
	require.NoError(t, err)
	require.Equal(t, task.TaskCompleted, got.Status)

	certs, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p-it", Types: []asset.Type{asset.TypeCertificate}})
	require.NoError(t, err)
	if len(certs) > 0 {
		require.Len(t, certs[0].Value, 64)
		_, ok := certs[0].Attrs["sans"]
		require.True(t, ok)
	}
}
