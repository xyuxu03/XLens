package asn_test

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/adapter/asn"
	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/event"
	"github.com/xyuxu/xlens/internal/core/task"
	"github.com/xyuxu/xlens/internal/storage/mem"
)

type fakeASN struct {
	ipRecords  map[string]*capability.ASNRecord
	asnRecords map[uint32]*capability.ASNRecord
}

func (f *fakeASN) ResolveIP(_ context.Context, ip string) (*capability.ASNRecord, error) {
	if r, ok := f.ipRecords[ip]; ok {
		return r, nil
	}
	return nil, context.DeadlineExceeded
}

func (f *fakeASN) ResolveASN(_ context.Context, n uint32) (*capability.ASNRecord, error) {
	if r, ok := f.asnRecords[n]; ok {
		return r, nil
	}
	return nil, context.DeadlineExceeded
}

func TestExecutorASNFindingsAndEdges(t *testing.T) {
	resolver := &fakeASN{
		ipRecords: map[string]*capability.ASNRecord{
			"8.8.8.8": {ASN: 15169, Country: "US", Registry: "arin", Prefixes: []string{"8.8.8.0/24"}},
		},
		asnRecords: map[uint32]*capability.ASNRecord{
			15169: {ASN: 15169, Org: "GOOGLE", Country: "US"},
		},
	}
	store := mem.New()
	graph := asset.NewGraph(store, slog.New(slog.DiscardHandler))
	engine := task.New(task.Config{}, store, graph, event.NewBus(), slog.New(slog.DiscardHandler))
	require.NoError(t, engine.Start(context.Background()))
	require.NoError(t, engine.Register(asn.NewExecutor(resolver)))

	tsk := &task.Task{ProjectID: "p1", Kind: "capability:asn"}
	require.NoError(t, engine.SubmitTask(context.Background(), tsk, []*task.Job{
		{Capability: "asn", Params: map[string]any{"ips": []string{"8.8.8.8", "not-an-ip"}}},
	}))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, engine.Wait(ctx, tsk.ID))

	got, err := store.GetTask(context.Background(), tsk.ID)
	require.NoError(t, err)
	require.Equal(t, task.TaskCompleted, got.Status)

	asns, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p1", Types: []asset.Type{asset.TypeASN}})
	require.NoError(t, err)
	require.Len(t, asns, 1)
	require.Equal(t, "AS15169", asns[0].Value)
	require.Equal(t, "GOOGLE", asns[0].Attrs["org"])
	require.Equal(t, "US", asns[0].Attrs["country"])

	edges, neighbors, err := store.ListAssetEdges(context.Background(), asns[0].ID)
	require.NoError(t, err)
	require.Len(t, edges, 1)
	require.Equal(t, asset.RelAnnouncedBy, edges[0].Relation)
	require.Len(t, neighbors, 2)
	ipNeighbor := false
	for _, n := range neighbors {
		if n.Type == asset.TypeIP && n.Value == "8.8.8.8" {
			ipNeighbor = true
		}
	}
	require.True(t, ipNeighbor)
}

func TestExecutorBadParams(t *testing.T) {
	resolver := &fakeASN{}
	store := mem.New()
	engine := task.New(task.Config{}, store, nil, event.NewBus(), slog.New(slog.DiscardHandler))
	require.NoError(t, engine.Start(context.Background()))
	require.NoError(t, engine.Register(asn.NewExecutor(resolver)))

	for _, p := range []map[string]any{
		{},
		{"ips": []string{"not-an-ip"}},
	} {
		tsk := &task.Task{ProjectID: "p1", Kind: "capability:asn"}
		require.NoError(t, engine.SubmitTask(context.Background(), tsk, []*task.Job{{Capability: "asn", Params: p}}))
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		require.NoError(t, engine.Wait(ctx, tsk.ID))
		got, err := store.GetTask(context.Background(), tsk.ID)
		require.NoError(t, err)
		require.Equal(t, task.TaskFailed, got.Status)
	}
}
