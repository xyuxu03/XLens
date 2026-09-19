package tlsx_test

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/adapter/tlsx"
	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/event"
	"github.com/xyuxu/xlens/internal/core/task"
	"github.com/xyuxu/xlens/internal/storage/mem"
)

const fp = "a1b2c3d4e5f60718a1b2c3d4e5f60718a1b2c3d4e5f60718a1b2c3d4e5f60718"

type fakeInspector struct {
	results map[string]capability.TLSResult
}

func (f *fakeInspector) Inspect(ctx context.Context, q capability.TLSQuery, emit func(capability.TLSResult) error) error {
	for _, h := range q.Hosts {
		if r, ok := f.results[h]; ok {
			if err := emit(r); err != nil {
				return err
			}
		}
	}
	return nil
}

func TestExecutorCertFindingAndEdges(t *testing.T) {
	inspector := &fakeInspector{results: map[string]capability.TLSResult{
		"www.scanme.sh:443": {
			Host: "www.scanme.sh", Port: "443", CN: "scanme.sh",
			SANs:              []string{"scanme.sh", "www.scanme.sh"},
			FingerprintSHA256: fp,
			NotBefore:         time.Now().Add(-time.Hour),
			NotAfter:          time.Now().Add(720 * time.Hour),
			TLSVersion:        "TLS 1.3",
			Cipher:            "TLS_AES_256_GCM_SHA384",
		},
		"bad.scanme.sh:443": {Host: "bad.scanme.sh:443"},
	}}
	store := mem.New()
	graph := asset.NewGraph(store, slog.New(slog.DiscardHandler))
	engine := task.New(task.Config{}, store, graph, event.NewBus(), slog.New(slog.DiscardHandler))
	require.NoError(t, engine.Start(context.Background()))
	require.NoError(t, engine.Register(tlsx.NewExecutor(inspector)))

	tsk := &task.Task{ProjectID: "p1", Kind: "capability:tlsx"}
	require.NoError(t, engine.SubmitTask(context.Background(), tsk, []*task.Job{
		{Capability: "tlsx", Params: map[string]any{
			"hosts": []string{"www.scanme.sh:443", "bad.scanme.sh:443"},
		}},
	}))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, engine.Wait(ctx, tsk.ID))

	got, err := store.GetTask(context.Background(), tsk.ID)
	require.NoError(t, err)
	require.Equal(t, task.TaskCompleted, got.Status)

	certs, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p1", Types: []asset.Type{asset.TypeCertificate}})
	require.NoError(t, err)
	require.Len(t, certs, 1)
	require.Equal(t, fp, certs[0].Value)
	require.Equal(t, "scanme.sh", certs[0].Attrs["cn"])
	sans, _ := certs[0].Attrs["sans"].([]string)
	require.ElementsMatch(t, []string{"scanme.sh", "www.scanme.sh"}, sans)

	edges, neighbors, err := store.ListAssetEdges(context.Background(), certs[0].ID)
	require.NoError(t, err)
	require.Len(t, edges, 1)
	require.Equal(t, asset.RelIssuedFor, edges[0].Relation)
	require.Len(t, neighbors, 2)
}

func TestExecutorBadParams(t *testing.T) {
	inspector := &fakeInspector{}
	store := mem.New()
	engine := task.New(task.Config{}, store, nil, event.NewBus(), slog.New(slog.DiscardHandler))
	require.NoError(t, engine.Start(context.Background()))
	require.NoError(t, engine.Register(tlsx.NewExecutor(inspector)))

	tsk := &task.Task{ProjectID: "p1", Kind: "capability:tlsx"}
	require.NoError(t, engine.SubmitTask(context.Background(), tsk, []*task.Job{
		{Capability: "tlsx", Params: map[string]any{}},
	}))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, engine.Wait(ctx, tsk.ID))
	got, err := store.GetTask(context.Background(), tsk.ID)
	require.NoError(t, err)
	require.Equal(t, task.TaskFailed, got.Status)
}
