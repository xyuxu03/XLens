package asset_test

import (
	"context"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

func newGraph(t *testing.T) (*asset.Graph, *storage.Store) {
	store := storagetest.Open(t)
	storagetest.SeedProject(t, store, "p1")
	storagetest.SeedScan(t, store, "p1", "t1")
	storagetest.SeedScan(t, store, "p1", "t2")
	g := asset.NewGraph(store, slog.New(slog.DiscardHandler))
	return g, store
}

func TestGraphIngestCreatesAssetEdgeAndTarget(t *testing.T) {
	g, store := newGraph(t)
	ctx := context.Background()

	a, err := g.Ingest(ctx, "p1", "t1", asset.Finding{
		Type:   asset.TypeSubdomain,
		Value:  "WWW.ScanMe.SH.",
		Attrs:  map[string]any{"ip_hint": "1.2.3.4"},
		Tags:   []string{"passive"},
		Source: "subfinder",
		Relations: []asset.FindingRelation{
			{Relation: asset.RelSubdomainOf, Target: asset.Ref{Type: asset.TypeDomain, Value: "scanme.sh"}},
			{Relation: asset.RelResolvesTo, Target: asset.Ref{Type: asset.TypeIP, Value: "1.2.3.4"}},
		},
	})
	require.NoError(t, err)
	require.Equal(t, "www.scanme.sh", a.Value)
	require.Len(t, a.ID, 64)

	sub, err := store.GetAsset(ctx, a.ID)
	require.NoError(t, err)
	require.Equal(t, "subfinder", sub.Source)
	require.Equal(t, "t1", sub.SourceScanID)
	require.Equal(t, "www.scanme.sh", sub.Value)
	require.Equal(t, []string{"passive"}, sub.Tags)

	domains, err := store.ListAssets(ctx, asset.AssetQuery{ProjectID: "p1", Types: []asset.Type{asset.TypeDomain}})
	require.NoError(t, err)
	require.Len(t, domains, 1)
	require.Equal(t, "scanme.sh", domains[0].Value)

	ips, err := store.ListAssets(ctx, asset.AssetQuery{ProjectID: "p1", Types: []asset.Type{asset.TypeIP}})
	require.NoError(t, err)
	require.Len(t, ips, 1)

	edges, neighbors, err := store.ListAssetEdges(ctx, a.ID)
	require.NoError(t, err)
	require.Len(t, edges, 2)
	require.Len(t, neighbors, 3)

	taskAssets, err := store.ListAssets(ctx, asset.AssetQuery{ProjectID: "p1"})
	require.NoError(t, err)
	require.Len(t, taskAssets, 3)
	for _, a := range taskAssets {
		require.Equal(t, "t1", a.SourceScanID)
	}
}

func TestGraphIngestMergesOnReingest(t *testing.T) {
	g, store := newGraph(t)
	ctx := context.Background()

	_, err := g.Ingest(ctx, "p1", "t1", asset.Finding{
		Type: asset.TypeURL, Value: "https://scanme.sh/", Source: "httpx",
		Attrs: map[string]any{"title": "old"}, Tags: []string{"a"},
	})
	require.NoError(t, err)
	_, err = g.Ingest(ctx, "p1", "t2", asset.Finding{
		Type: asset.TypeURL, Value: "https://scanme.sh/", Source: "httpx",
		Attrs: map[string]any{"status_code": 200}, Tags: []string{"b"},
	})
	require.NoError(t, err)

	urls, err := store.ListAssets(ctx, asset.AssetQuery{ProjectID: "p1", Types: []asset.Type{asset.TypeURL}})
	require.NoError(t, err)
	require.Len(t, urls, 1)
	require.Equal(t, "t2", urls[0].SourceScanID)
	require.EqualValues(t, 200, urls[0].Attrs["status_code"]) // JSON round-trips numbers as float64
	require.Equal(t, "old", urls[0].Attrs["title"])
	require.ElementsMatch(t, []string{"a", "b"}, urls[0].Tags)
}

func TestGraphReversedRelation(t *testing.T) {
	g, store := newGraph(t)
	ctx := context.Background()

	a, err := g.Ingest(ctx, "p1", "t1", asset.Finding{
		Type: asset.TypeIP, Value: "1.2.3.4", Source: "dnsx",
		Relations: []asset.FindingRelation{
			{Relation: asset.RelResolvesTo, Target: asset.Ref{Type: asset.TypeSubdomain, Value: "www.scanme.sh"}, Reversed: true},
		},
	})
	require.NoError(t, err)

	edges, _, err := store.ListAssetEdges(ctx, a.ID)
	require.NoError(t, err)
	require.Len(t, edges, 1)
	require.Equal(t, asset.RelResolvesTo, edges[0].Relation)

	sub, err := store.GetAsset(ctx, edges[0].SrcID)
	require.NoError(t, err)
	require.Equal(t, asset.TypeSubdomain, sub.Type)
	require.Equal(t, "www.scanme.sh", sub.Value)

	dst, err := store.GetAsset(ctx, edges[0].DstID)
	require.NoError(t, err)
	require.Equal(t, asset.TypeIP, dst.Type)
	require.Equal(t, "1.2.3.4", dst.Value)
}

func TestGraphIngestInvalidFinding(t *testing.T) {
	g, _ := newGraph(t)
	_, err := g.Ingest(context.Background(), "p1", "t1", asset.Finding{
		Type: asset.TypeIP, Value: "not-an-ip",
	})
	require.ErrorIs(t, err, asset.ErrInvalidValue)
}

func TestGraphRelationTargetKeepsSource(t *testing.T) {
	g, store := newGraph(t)
	ctx := context.Background()

	_, err := g.Ingest(ctx, "p1", "t0", asset.Finding{
		Type: asset.TypeIP, Value: "1.2.3.4", Source: "dnsx",
	})
	require.NoError(t, err)

	_, err = g.Ingest(ctx, "p1", "t1", asset.Finding{
		Type: asset.TypeSubdomain, Value: "x.scanme.sh", Source: "subfinder",
		Relations: []asset.FindingRelation{
			{Relation: asset.RelResolvesTo, Target: asset.Ref{Type: asset.TypeIP, Value: "1.2.3.4"}},
		},
	})
	require.NoError(t, err)

	ips, err := store.ListAssets(ctx, asset.AssetQuery{ProjectID: "p1", Types: []asset.Type{asset.TypeIP}})
	require.NoError(t, err)
	require.Len(t, ips, 1)
	require.Equal(t, "dnsx", ips[0].Source)
}
