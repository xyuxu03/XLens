package exec_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/capability/capabilitytest"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/exec"
	"github.com/xyuxu/xlens/internal/scanner/merger"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

func mergerEmit(t *testing.T, store *storage.Store, capability string) model.EmitFunc {
	t.Helper()
	m := merger.New(store, merger.Config{ProjectID: "p1", ScanID: "s1", StageID: "st-s1", Capability: capability}, nil)
	return func(ctx context.Context, f asset.Finding) error {
		_, err := m.Process(ctx, f)
		return err
	}
}

func TestResolveExecutorEndToEnd(t *testing.T) {
	store := storagetest.Open(t)
	storagetest.SeedProject(t, store, "p1")
	storagetest.SeedScan(t, store, "p1", "s1")
	ex := exec.Resolve(&capabilitytest.FakeResolver{Results: map[string]capability.ResolveResult{
		"a.example.com": {IPs: []string{"8.8.8.8"}, CNAME: "cdn.example.net"},
	}}, capability.ResolveQuery{})
	job := &model.Job{Inputs: json.RawMessage(`[{"name":"a.example.com"}]`)}
	require.NoError(t, ex.Execute(context.Background(), job, mergerEmit(t, store, "resolve")))

	sub, err := store.GetAsset(context.Background(), asset.ID("p1", asset.TypeSubdomain, "a.example.com"))
	require.NoError(t, err)
	edges, _, err := store.ListAssetEdges(context.Background(), sub.ID)
	require.NoError(t, err)
	require.NotEmpty(t, edges)

	obs, err := store.ListObservations(context.Background(), model.ObservationQuery{ScanID: "s1"})
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(obs), 2) // subdomain + ip
}

func TestPortExecutorEndToEnd(t *testing.T) {
	store := storagetest.Open(t)
	storagetest.SeedProject(t, store, "p1")
	storagetest.SeedScan(t, store, "p1", "s1")
	ex := exec.Port(fakePortScanner{results: []capability.PortResult{
		{IP: "8.8.8.8", Port: 443, Proto: "tcp", TLS: true},
	}}, capability.PortScanQuery{})
	job := &model.Job{Inputs: json.RawMessage(`[{"host":"8.8.8.8"}]`)}
	require.NoError(t, ex.Execute(context.Background(), job, mergerEmit(t, store, "port_scan")))

	port, err := store.GetAsset(context.Background(), asset.ID("p1", asset.TypePort, "8.8.8.8/443/tcp"))
	require.NoError(t, err)
	require.NotNil(t, port)

	obs, err := store.ListObservations(context.Background(), model.ObservationQuery{ScanID: "s1", SubjectType: "port"})
	require.NoError(t, err)
	require.Len(t, obs, 1)
	require.Equal(t, "open", obs[0].State)
}

type fakePortScanner struct{ results []capability.PortResult }

func (f fakePortScanner) Scan(ctx context.Context, q capability.PortScanQuery, emit func(capability.PortResult) error) error {
	for _, r := range f.results {
		if err := emit(r); err != nil {
			return err
		}
	}
	return nil
}
