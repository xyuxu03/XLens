package merger

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

// fakeContentStore is a minimal Store + asset.ContentStore with a
// controllable failure switch, so the content lifecycle is tested without
// the PG-backed storage store.
type fakeContentStore struct {
	assets   map[string]*asset.Asset
	blobs    map[string]contentBlobRow
	obs      int
	failPut  error
	putCalls int
}

type contentBlobRow struct {
	contentType string
	body        []byte
}

func (f *fakeContentStore) UpsertAsset(_ context.Context, a *asset.Asset) error {
	f.assets[a.ID] = a
	return nil
}

func (f *fakeContentStore) UpsertEdge(_ context.Context, e *asset.Edge) error { return nil }

func (f *fakeContentStore) RecordObservation(_ context.Context, o *model.Observation) error {
	f.obs++
	return nil
}

func (f *fakeContentStore) UpsertEndpoint(ctx context.Context, ep *model.Endpoint) error { return nil }

func (f *fakeContentStore) GetEndpoint(ctx context.Context, id string) (*model.Endpoint, error) {
	return nil, model.ErrNotFound
}

func (f *fakeContentStore) ListEndpoints(ctx context.Context, q model.EndpointQuery) ([]*model.Endpoint, error) {
	return nil, nil
}

func (f *fakeContentStore) CountEndpoints(ctx context.Context, q model.EndpointQuery) (int, error) {
	return 0, nil
}

func (f *fakeContentStore) PutContentBlob(_ context.Context, hash, contentType string, body []byte) error {
	f.putCalls++
	if f.failPut != nil {
		return f.failPut
	}
	if f.blobs == nil {
		f.blobs = map[string]contentBlobRow{}
	}
	f.blobs[hash] = contentBlobRow{contentType: contentType, body: body}
	return nil
}

// TestMergerWritesContentBlobAndStripsBody pins the evidence lifecycle: the
// blob is persisted (content-addressed), the asset carries body_hash only,
// and the raw body never reaches attrs/observation JSON.
func TestMergerWritesContentBlobAndStripsBody(t *testing.T) {
	store := &fakeContentStore{assets: map[string]*asset.Asset{}}
	m := New(store, baseCfg(nil, Strict), nil)
	body := []byte("api_key = AKIAIOSFODNN7EXAMPLE")
	hash := asset.ContentHash(body)

	ok, err := m.Process(context.Background(), asset.Finding{
		Type:    asset.TypeSecret,
		Value:   "AKIAIOSFODNN7EXAMPLE",
		Attrs:   map[string]any{"kind": "aws-access-key-id", "body_hash": hash},
		Source:  "sensitive_scan",
		Content: &asset.FindingContent{Hash: hash, ContentType: "text/html", Body: body},
	})
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, 1, store.putCalls)
	require.Equal(t, body, store.blobs[hash].body)
	require.Equal(t, "text/html", store.blobs[hash].contentType)

	a := store.assets[asset.ID("p1", asset.TypeSecret, "AKIAIOSFODNN7EXAMPLE")]
	require.NotNil(t, a)
	require.Equal(t, hash, a.Attrs["body_hash"])
	raw, err := json.Marshal(a.Attrs)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "AKIAIOSFODNN7EXAMPLE", "the raw body must not land in asset attrs")
}

// TestMergerContentWriteFailureRollsBack: a failed blob write fails the
// finding BEFORE any asset/observation write — no asset-without-evidence
// success state can exist.
func TestMergerContentWriteFailureRollsBack(t *testing.T) {
	store := &fakeContentStore{assets: map[string]*asset.Asset{}, failPut: errors.New("blob store down")}
	m := New(store, baseCfg(nil, Strict), nil)

	ok, err := m.Process(context.Background(), asset.Finding{
		Type:    asset.TypeSecret,
		Value:   "hunter2",
		Source:  "sensitive_scan",
		Content: &asset.FindingContent{ContentType: "text/html", Body: []byte("password=hunter2")},
	})
	require.Error(t, err)
	require.False(t, ok)
	require.Contains(t, err.Error(), "persist content evidence")
	require.Empty(t, store.assets, "no asset may be written when the evidence is missing")
	require.Zero(t, store.obs, "no observation may be written either")
}

// TestMergerContentWithoutStoreSupport: a store without ContentStore support
// refuses content-bearing findings explicitly instead of dropping evidence.
func TestMergerContentWithoutStoreSupport(t *testing.T) {
	store := &fakeContentStore{assets: map[string]*asset.Asset{}, failPut: nil}
	// Strip the content support by wrapping with a type that lacks it.
	bare := &bareStore{inner: store}
	m := New(bare, baseCfg(nil, Strict), nil)
	ok, err := m.Process(context.Background(), asset.Finding{
		Type: asset.TypeSecret, Value: "x",
		Content: &asset.FindingContent{Body: []byte("body")},
	})
	require.Error(t, err)
	require.False(t, ok)
	require.Contains(t, err.Error(), "no content support")
}

// TestMergerEmptyContentRejected: a finding that promises content but
// carries none is a caller bug, never a silent clean pass.
func TestMergerEmptyContentRejected(t *testing.T) {
	store := &fakeContentStore{assets: map[string]*asset.Asset{}}
	m := New(store, baseCfg(nil, Strict), nil)
	ok, err := m.Process(context.Background(), asset.Finding{
		Type: asset.TypeSecret, Value: "x",
		Content: &asset.FindingContent{Hash: asset.ContentHash([]byte("x"))},
	})
	require.Error(t, err)
	require.False(t, ok)
	require.Contains(t, err.Error(), "empty content evidence")
}

// bareStore hides the ContentStore capability of the inner store, emulating
// minimal test stores.
type bareStore struct{ inner *fakeContentStore }

func (b *bareStore) UpsertAsset(ctx context.Context, a *asset.Asset) error {
	return b.inner.UpsertAsset(ctx, a)
}
func (b *bareStore) UpsertEdge(ctx context.Context, e *asset.Edge) error {
	return b.inner.UpsertEdge(ctx, e)
}
func (b *bareStore) RecordObservation(ctx context.Context, o *model.Observation) error {
	return b.inner.RecordObservation(ctx, o)
}
func (b *bareStore) UpsertEndpoint(ctx context.Context, ep *model.Endpoint) error {
	return b.inner.UpsertEndpoint(ctx, ep)
}
func (b *bareStore) GetEndpoint(ctx context.Context, id string) (*model.Endpoint, error) {
	return b.inner.GetEndpoint(ctx, id)
}
func (b *bareStore) ListEndpoints(ctx context.Context, q model.EndpointQuery) ([]*model.Endpoint, error) {
	return b.inner.ListEndpoints(ctx, q)
}
func (b *bareStore) CountEndpoints(ctx context.Context, q model.EndpointQuery) (int, error) {
	return b.inner.CountEndpoints(ctx, q)
}
