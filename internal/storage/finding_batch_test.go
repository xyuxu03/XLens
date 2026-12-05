// Transactional finding-batch writer: one flush = one PostgreSQL
// transaction. These tests pin the three contract points the emit path
// depends on: parity with the single-item writes, all-or-nothing rollback,
// and stable event seq/cursor semantics for the notification feed.
package storage_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

type batchFixture struct {
	store *storage.Store
	ctx   context.Context
	pid   string
	now   time.Time
}

func newBatchFixture(t *testing.T) *batchFixture {
	t.Helper()
	store := storagetest.Open(t)
	storagetest.SeedProject(t, store, "p1")
	storagetest.SeedScanWithStage(t, store, "p1", "s1", "st-s1")
	return &batchFixture{store: store, ctx: context.Background(), pid: "p1", now: time.Now().UTC()}
}

// sample builds one consolidated finding batch: a content blob, two assets
// (subject + relation target), one edge, one endpoint, one observation and
// two events.
func (f *batchFixture) sample(n string, now time.Time) ([]asset.FindingContent, []*asset.Asset, []*asset.Edge, []*model.Endpoint, []*model.Observation, []*model.ScanEvent) {
	blobBody := []byte("evidence body " + n)
	sub := &asset.Asset{
		ID: asset.ID(f.pid, asset.TypeSubdomain, n+".example.com"), ProjectID: f.pid,
		Type: asset.TypeSubdomain, Value: n + ".example.com",
		Attrs: map[string]any{"title": "A"}, Tags: []string{"live"},
		Source: "test", SourceScanID: "s1", FirstSeen: now, LastSeen: now,
	}
	ip := &asset.Asset{
		ID: asset.ID(f.pid, asset.TypeIP, "203.0.113.7"), ProjectID: f.pid,
		Type: asset.TypeIP, Value: "203.0.113.7", FirstSeen: now, LastSeen: now,
	}
	edge := &asset.Edge{
		ID:        asset.EdgeID(f.pid, sub.ID, ip.ID, asset.RelResolvesTo),
		ProjectID: f.pid, SrcID: sub.ID, DstID: ip.ID, Relation: asset.RelResolvesTo,
		Attrs: map[string]any{"req": "A"}, FirstSeen: now, LastSeen: now,
	}
	endpoint := &model.Endpoint{
		ID: "ep-" + n, ProjectID: f.pid, Method: "GET", URL: "https://" + n + ".example.com/login",
		StatusCode: 401, AuthRequired: true, Source: "katana", Confidence: "candidate",
		FirstSeen: now, LastSeen: now,
	}
	obs := &model.Observation{
		ID: "obs-" + n, ScanID: "s1", StageID: "st-s1", Capability: "resolve",
		SubjectType: asset.TypeSubdomain, SubjectValue: n + ".example.com", State: "alive",
		Attrs: map[string]any{"title": "A"}, ObservedAt: now,
	}
	events := []*model.ScanEvent{
		{ScanID: "s1", Type: "asset_discovered", Payload: map[string]any{"value": n, "n": 0}, CreatedAt: now},
		{ScanID: "s1", Type: "asset_discovered", Payload: map[string]any{"value": n, "n": 1}, CreatedAt: now.Add(time.Second)},
	}
	return []asset.FindingContent{{Hash: asset.ContentHash(blobBody), ContentType: "text/html", Body: blobBody}},
		[]*asset.Asset{sub, ip}, []*asset.Edge{edge}, []*model.Endpoint{endpoint},
		[]*model.Observation{obs}, events
}

// TestWriteFindingBatchMatchesSequentialWrites: one transaction must leave
// exactly the rows the individual single-item writes leave.
func TestWriteFindingBatchMatchesSequentialWrites(t *testing.T) {
	batched := newBatchFixture(t)
	seq := newBatchFixture(t)

	// Batched: one WriteFindingBatch call.
	b1, a1, ed1, ep1, ob1, ev1 := batched.sample("a", time.Now().UTC())
	require.NoError(t, batched.store.WriteFindingBatch(batched.ctx, b1, a1, ed1, ep1, ob1, ev1))

	// Sequential: the same items through the single-item interfaces.
	b2, a2, ed2, ep2, ob2, ev2 := seq.sample("a", time.Now().UTC())
	require.NoError(t, seq.store.PutContentBlob(seq.ctx, b2[0].Hash, b2[0].ContentType, b2[0].Body))
	for _, a := range a2 {
		require.NoError(t, seq.store.UpsertAsset(seq.ctx, a))
	}
	for _, e := range ed2 {
		require.NoError(t, seq.store.UpsertEdge(seq.ctx, e))
	}
	require.NoError(t, seq.store.UpsertEndpoint(seq.ctx, ep2[0]))
	require.NoError(t, seq.store.RecordObservation(seq.ctx, ob2[0]))
	for _, ev := range ev2 {
		_, err := seq.store.AppendEvent(seq.ctx, ev)
		require.NoError(t, err)
	}

	assertSameState := func(f *batchFixture) {
		assets, err := f.store.ListAssets(f.ctx, asset.AssetQuery{ProjectID: f.pid})
		require.NoError(t, err)
		require.Len(t, assets, 2)
		edges, neighbors, err := f.store.ListAssetEdges(f.ctx, assets[0].ID)
		require.NoError(t, err)
		require.Len(t, edges, 1, "the subject's relation edge is preserved")
		require.Len(t, neighbors, 2, "the edge links both subject and target")
		obs, err := f.store.ListObservations(f.ctx, model.ObservationQuery{ScanID: "s1"})
		require.NoError(t, err)
		require.Len(t, obs, 1)
		eps, err := f.store.ListEndpoints(f.ctx, model.EndpointQuery{ProjectID: f.pid})
		require.NoError(t, err)
		require.Len(t, eps, 1)
		require.True(t, eps[0].AuthRequired)
		events, err := f.store.ListEventsByType(f.ctx, "s1", 0, "asset_discovered", 0)
		require.NoError(t, err)
		require.Len(t, events, 2)
	}
	assertSameState(batched)
	assertSameState(seq)

	// Attr/tag/source parity compared row by row.
	bAssets, err := batched.store.ListAssets(batched.ctx, asset.AssetQuery{ProjectID: batched.pid})
	require.NoError(t, err)
	sAssets, err := seq.store.ListAssets(seq.ctx, asset.AssetQuery{ProjectID: seq.pid})
	require.NoError(t, err)
	single := map[string]asset.Asset{}
	for _, a := range sAssets {
		single[string(a.Type)+"|"+a.Value] = *a
	}
	for _, ba := range bAssets {
		sa, ok := single[string(ba.Type)+"|"+ba.Value]
		require.True(t, ok)
		require.Equal(t, sa.Attrs, ba.Attrs)
		require.ElementsMatch(t, sa.Tags, ba.Tags)
		require.Equal(t, sa.Source, ba.Source)
	}
}

// TestWriteFindingBatchRollsBackWholeBatch: a failure at ANY point in the
// transaction leaves NO rows of that batch behind (no half-flushed state);
// the batch can simply be retried afterwards.
func TestWriteFindingBatchRollsBackWholeBatch(t *testing.T) {
	f := newBatchFixture(t)
	b, a, ed, ep, ob, ev := f.sample("a", time.Now().UTC())

	// Corrupt one observation with a dangling scan FK — the write fails
	// AFTER the blobs/assets/edges succeeded inside the transaction.
	bad := *ob[0]
	bad.ID = "obs-bad"
	bad.ScanID = "missing-scan"
	require.Error(t, f.store.WriteFindingBatch(f.ctx, b, a, ed, ep, []*model.Observation{&bad}, ev))

	assets, err := f.store.ListAssets(f.ctx, asset.AssetQuery{ProjectID: f.pid})
	require.NoError(t, err)
	require.Empty(t, assets, "the whole batch rolled back")
	events, err := f.store.ListEvents(f.ctx, "s1", 0, 10)
	require.NoError(t, err)
	require.Empty(t, events)
	obs, err := f.store.ListObservations(f.ctx, model.ObservationQuery{ScanID: "s1"})
	require.NoError(t, err)
	require.Empty(t, obs)
	_, err = f.store.GetEndpoint(f.ctx, "ep-a")
	require.ErrorIs(t, err, model.ErrNotFound)

	// The same batch retried end-to-end after the rollback.
	require.NoError(t, f.store.WriteFindingBatch(f.ctx, b, a, ed, ep, ob, ev))
	assets, err = f.store.ListAssets(f.ctx, asset.AssetQuery{ProjectID: f.pid})
	require.NoError(t, err)
	require.Len(t, assets, 2)
	_, err = f.store.GetEndpoint(f.ctx, "ep-a")
	require.NoError(t, err)
}

// TestWriteFindingBatchEventSeqStableAndCursor: batch-appended events keep a
// globally monotonic, insertion-ordered seq, and the notification drain
// pattern (ListEventsSince + advance cursor to the last processed seq) sees
// every event exactly once across batches.
func TestWriteFindingBatchEventSeqStableAndCursor(t *testing.T) {
	f := newBatchFixture(t)
	_, _, _, _, _, evA := f.sample("a", time.Now().UTC())
	_, _, _, _, _, evB := f.sample("b", time.Now().UTC().Add(time.Minute))

	require.NoError(t, f.store.WriteFindingBatch(f.ctx, nil, nil, nil, nil, nil, evA))
	require.NoError(t, f.store.WriteFindingBatch(f.ctx, nil, nil, nil, nil, nil, evB))

	all, err := f.store.ListEventsSince(f.ctx, 0, 100)
	require.NoError(t, err)
	require.Len(t, all, len(evA)+len(evB))
	last := int64(0)
	for _, ev := range all {
		require.Greater(t, ev.Seq, last, "seq is strictly increasing")
		last = ev.Seq
	}

	// The notification worker drains in pages, advancing the cursor.
	seen := 0
	cursor := int64(0)
	for {
		page, err := f.store.ListEventsSince(f.ctx, cursor, 3)
		require.NoError(t, err)
		if len(page) == 0 {
			break
		}
		seen += len(page)
		cursor = page[len(page)-1].Seq
	}
	require.Equal(t, len(evA)+len(evB), seen, "exactly-once delivery across paged batches")
}
