package merger

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// newMergerAndStore opens an isolated PG store and returns a merger bound to
// it plus the store itself for result inspection.
func newMergerAndStore(t *testing.T, scope *Scope, enforce string) (*Merger, *storage.Store) {
	t.Helper()
	store := storagetest.Open(t)
	storagetest.SeedProject(t, store, "p1")
	storagetest.SeedScanWithStage(t, store, "p1", "s1", "st-s1")
	m := New(store, baseCfg(scope, enforce), nil)
	return m, store
}

// TestPrepareBatchMergesDuplicates pins the in-batch consolidation: two
// findings of the same (type, value) become ONE asset write with unioned
// tags, right-wins attrs, the latest non-empty source, first seen kept, and
// ONE observation with the merged attrs.
func TestPrepareBatchMergesDuplicates(t *testing.T) {
	m, _ := newMergerAndStore(t, nil, Strict)
	t1 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	t2 := t1.Add(2 * time.Minute)
	m.WithClock(func() time.Time { return t2 })

	p, err := m.PrepareBatch([]asset.Finding{
		{Type: asset.TypeSubdomain, Value: "a.example.com", Attrs: map[string]any{"title": "first", "keep": "yes"},
			Tags: []string{"tag-a"}, Source: "subfinder"},
		{Type: asset.TypeSubdomain, Value: "a.example.com", Attrs: map[string]any{"title": "second"},
			Tags: []string{"tag-b"}, Source: "dnsx"},
	})
	require.NoError(t, err)
	require.Equal(t, []bool{true, true}, p.Ingested)
	require.Len(t, p.Assets, 1, "duplicates collapse to one asset")

	a := p.Assets[0]
	require.Equal(t, "a.example.com", a.Value)
	require.Equal(t, map[string]any{"title": "second", "keep": "yes"}, a.Attrs, "attrs merge right-wins per key")
	require.ElementsMatch(t, []string{"tag-a", "tag-b"}, a.Tags, "tags union")
	require.Equal(t, "dnsx", a.Source, "latest non-empty source wins")
	require.Len(t, p.Observations, 1, "one observation per idempotency key")
	require.Equal(t, map[string]any{"title": "second", "keep": "yes"}, p.Observations[0].Attrs)
	require.Equal(t, t2, p.Observations[0].ObservedAt, "latest observation time wins")
	require.Empty(t, p.Edges)
}

// TestPrepareBatchDropsPreserveSinglePathSemantics checks scope/egress
// decisions are identical to the single-finding path.
func TestPrepareBatchDropsPreserveSinglePathSemantics(t *testing.T) {
	sc, err := NewScope([]string{"example.com"}, nil)
	require.NoError(t, err)

	single, store1 := newMergerAndStore(t, sc, Strict)
	batch, store2 := newMergerAndStore(t, sc, Strict)
	findings := []asset.Finding{
		{Type: asset.TypeSubdomain, Value: "a.example.com", Source: "s"},
		{Type: asset.TypeSubdomain, Value: "evil.com", Source: "s"},
	}

	for _, f := range findings {
		_, err := single.Process(context.Background(), f)
		require.NoError(t, err)
	}
	p, err := batch.PrepareBatch(findings)
	require.NoError(t, err)
	require.Equal(t, []bool{true, false}, p.Ingested, "same accept/drop sequence as the single path")

	// Persist the batch through the one-transaction writer and compare the
	// visible end state with the single path's.
	require.NoError(t, store2.WriteFindingBatch(context.Background(), p.Blobs, p.Assets, p.Edges,
		p.Endpoints, p.Observations, nil))
	one, err := store1.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p1"})
	require.NoError(t, err)
	two, err := store2.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p1"})
	require.NoError(t, err)
	require.Len(t, one, 1)
	require.Len(t, two, 1)
	require.Equal(t, one[0].Value, two[0].Value)
}

// TestPrepareBatchDetectTagsOutOfScope: detect mode tags the finding instead
// of dropping it — identical to Process.
func TestPrepareBatchDetectTagsOutOfScope(t *testing.T) {
	sc, _ := NewScope([]string{"example.com"}, nil)
	m, _ := newMergerAndStore(t, sc, Detect)
	p, err := m.PrepareBatch([]asset.Finding{{Type: asset.TypeSubdomain, Value: "evil.com"}})
	require.NoError(t, err)
	require.Equal(t, []bool{true}, p.Ingested)
	require.Len(t, p.Assets, 1)
	require.Contains(t, p.Assets[0].Tags, "out_of_scope")
}

// TestPrepareBatchEndStateMatchesSingleFinding: a mixed batch (relations,
// endpoints, attrs) driven through the batch writer must leave exactly the
// rows the per-finding Processing leaves, including edges and endpoint rows.
func TestPrepareBatchEndStateMatchesSingleFinding(t *testing.T) {
	single, store1 := newMergerAndStore(t, nil, Strict)
	batch, store2 := newMergerAndStore(t, nil, Strict)
	findings := []asset.Finding{
		{Type: asset.TypeSubdomain, Value: "a.example.com",
			Relations: []asset.FindingRelation{{Relation: asset.RelResolvesTo, Target: asset.Ref{Type: asset.TypeIP, Value: "203.0.113.7"}}}},
		{Type: asset.TypeEndpoint, Value: "GET https://a.example.com/login", Attrs: map[string]any{"status_code": 401}, Source: "katana"},
		{Type: asset.TypeIP, Value: "198.51.100.9"},
	}
	for _, f := range findings {
		ok, err := single.Process(context.Background(), f)
		require.NoError(t, err)
		require.True(t, ok)
	}
	p, err := batch.PrepareBatch(findings)
	require.NoError(t, err)
	require.NoError(t, store2.WriteFindingBatch(context.Background(), p.Blobs, p.Assets, p.Edges,
		p.Endpoints, p.Observations, nil))

	for _, store := range []*storage.Store{store1, store2} {
		func() {
			ctx := context.Background()
			assets, err := store.ListAssets(ctx, asset.AssetQuery{ProjectID: "p1"})
			require.NoError(t, err)
			require.Len(t, assets, 4) // subdomain + its IP relation target + endpoint URL + IP
			obs, err := store.ListObservations(ctx, model.ObservationQuery{ScanID: "s1"})
			require.NoError(t, err)
			require.Len(t, obs, 3)
			eps, err := store.ListEndpoints(ctx, model.EndpointQuery{ProjectID: "p1"})
			require.NoError(t, err)
			require.Len(t, eps, 1)
			require.True(t, eps[0].AuthRequired, "401 endpoint is auth-gated")
			sa, err := store.GetAsset(ctx, asset.ID("p1", asset.TypeSubdomain, "a.example.com"))
			require.NoError(t, err)
			edges, _, err := store.ListAssetEdges(ctx, sa.ID)
			require.NoError(t, err)
			require.Len(t, edges, 1)
			require.Equal(t, asset.RelResolvesTo, edges[0].Relation)
		}()
	}
}

// TestPrepareBatchContentEvidenceLifecycle: content-bearing findings produce
// blobs BEFORE the asset references them, with body_hash in attrs; empty
// content fails the entire flush with nothing written.
func TestPrepareBatchContentEvidenceLifecycle(t *testing.T) {
	m, store := newMergerAndStore(t, nil, Strict)
	body := []byte("api_key = AKIAIOSFODNN7EXAMPLE")
	hash := asset.ContentHash(body)

	p, err := m.PrepareBatch([]asset.Finding{
		{Type: asset.TypeSecret, Value: "AKIAIOSFODNN7EXAMPLE",
			Content: &asset.FindingContent{ContentType: "text/html", Body: body}, Source: "sensitive_scan"},
		{Type: asset.TypeSubdomain, Value: "a.example.com"},
	})
	require.NoError(t, err)
	require.Len(t, p.Blobs, 1)
	require.Equal(t, hash, p.Blobs[0].Hash)
	require.Equal(t, body, p.Blobs[0].Body)
	require.Equal(t, map[string]any{"body_hash": hash}, p.Assets[0].Attrs, "asset carries body_hash only")

	// The atomic writer persists blob + asset together; an asset without its
	// evidence can never be observed.
	ctx := context.Background()
	require.NoError(t, store.WriteFindingBatch(ctx, p.Blobs, p.Assets, p.Edges, p.Endpoints, p.Observations, nil))
	a, err := store.GetAsset(ctx, asset.ID("p1", asset.TypeSecret, "AKIAIOSFODNN7EXAMPLE"))
	require.NoError(t, err)
	require.Equal(t, hash, a.Attrs["body_hash"])

	// A finding promising evidence but carrying none aborts the whole
	// batch before any write happens (all-or-nothing flush).
	p2, err := m.PrepareBatch([]asset.Finding{
		{Type: asset.TypeSubdomain, Value: "b.example.com"},
		{Type: asset.TypeSecret, Value: "x", Content: &asset.FindingContent{Hash: asset.ContentHash([]byte("x"))}},
	})
	require.Error(t, err)
	require.Nil(t, p2)
	var empty *EmptyContentError
	require.True(t, errors.As(err, &empty))

	// The error mode also matches the single-finding path.
	_, err = m.Process(ctx, asset.Finding{Type: asset.TypeSecret, Value: "x",
		Content: &asset.FindingContent{Hash: asset.ContentHash([]byte("x"))}})
	require.Error(t, err)
}

// TestPrepareBatchRelationFilterUnchanged: relation targets dropped by
// strict scope/egress in the single path are dropped in batches too.
func TestPrepareBatchRelationFilterUnchanged(t *testing.T) {
	sc, _ := NewScope([]string{"example.com"}, nil)
	single, store1 := newMergerAndStore(t, sc, Strict)
	batch, store2 := newMergerAndStore(t, sc, Strict)
	f := asset.Finding{Type: asset.TypeSubdomain, Value: "a.example.com",
		Relations: []asset.FindingRelation{
			{Relation: asset.RelResolvesTo, Target: asset.Ref{Type: asset.TypeIP, Value: "203.0.113.7"}},
			{Relation: asset.RelResolvesTo, Target: asset.Ref{Type: asset.TypeIP, Value: "10.9.9.9"}},
		},
	}
	// Both paths: egress denies the metadata-ish private target only when
	// deny_private is on; here the default policy allows private space, so
	// both relation targets survive. Strict scope drops nothing (IPs of
	// in-scope domains are derived findings).
	ok, err := single.Process(context.Background(), f)
	require.NoError(t, err)
	require.True(t, ok)
	p, err := batch.PrepareBatch([]asset.Finding{f})
	require.NoError(t, err)
	require.NoError(t, store2.WriteFindingBatch(context.Background(), p.Blobs, p.Assets, p.Edges,
		p.Endpoints, p.Observations, nil))
	for _, store := range []*storage.Store{store1, store2} {
		sa, err := store.GetAsset(context.Background(), asset.ID("p1", asset.TypeSubdomain, "a.example.com"))
		require.NoError(t, err)
		edges, _, err := store.ListAssetEdges(context.Background(), sa.ID)
		require.NoError(t, err)
		require.Len(t, edges, 2)
	}
}

// TestPrepareBatchSingleBlobForSharedBody: when the sensitive executor
// shares one page body across N findings (first carries Content, the rest
// reference body_hash — see exec.TestSensitiveScanSharesOneBodyPerPage),
// the prepared batch contains exactly ONE blob for the whole page.
func TestPrepareBatchSingleBlobForSharedBody(t *testing.T) {
	m := New(&fakeContentStore{assets: map[string]*asset.Asset{}}, baseCfg(nil, Strict), nil)
	body := []byte("token=AKIAIOSFODNN7EXAMPLE")
	hash := asset.ContentHash(body)
	batch := make([]asset.Finding, 0, 5)
	for i := 0; i < 5; i++ {
		f := asset.Finding{Type: asset.TypeSecret, Value: "AKIAIOSFODNN7EXAMPLE", Source: "sensitive_scan",
			Attrs: map[string]any{"body_hash": hash}}
		if i == 0 {
			f.Content = &asset.FindingContent{Hash: hash, ContentType: "text/html", Body: body}
		}
		batch = append(batch, f)
	}
	p, err := m.PrepareBatch(batch)
	require.NoError(t, err)
	require.Len(t, p.Observations, 1, "the five duplicate findings consolidate to one observation")
	for _, c := range p.Ingested {
		require.True(t, c)
	}
	require.Len(t, p.Blobs, 1, "one content-addressed blob for the shared page body")
	require.Equal(t, body, p.Blobs[0].Body)
	for _, a := range p.Assets {
		require.Equal(t, hash, a.Attrs["body_hash"], "every asset references the shared evidence")
	}
}

// TestPrepareBatchOutputIsReadOnly pins that PrepareBatch performs no store
// writes for drops-only batches either (fake store records any write).
func TestPrepareBatchOutputIsReadOnly(t *testing.T) {
	fake := &fakeContentStore{assets: map[string]*asset.Asset{}}
	m := New(fake, baseCfg(nil, Strict), nil)
	p, err := m.PrepareBatch([]asset.Finding{
		{Type: asset.TypeSubdomain, Value: "a.example.com", Source: "x"},
	})
	require.NoError(t, err)
	require.NotEmpty(t, p.Assets)
	require.Empty(t, fake.assets, "PrepareBatch must not touch the store")
}
