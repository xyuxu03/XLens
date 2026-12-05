package storage_test

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/storage"
)

// TestContentBlobRoundTripBytes pins the BYTEA boundary: raw bytes (PDF
// included) survive put/get unchanged — no TEXT round-trip, no lossy
// conversion.
func TestContentBlobRoundTripBytes(t *testing.T) {
	st, ctx := newStore(t)
	pdf := append([]byte("%PDF-1.4\n"), []byte{0x00, 0x01, 0xFF, 0xFE}...)
	hash := asset.ContentHash(pdf)
	require.NoError(t, st.PutContentBlob(ctx, hash, "application/pdf", pdf))

	blob, err := st.GetContentBlob(ctx, hash)
	require.NoError(t, err)
	require.Equal(t, pdf, blob.Content, "raw bytes must survive the storage round trip")
	require.Equal(t, "application/pdf", blob.ContentType)
	require.Equal(t, int64(len(pdf)), blob.Size)

	// Idempotent re-put keeps the original content (content-addressed).
	require.NoError(t, st.PutContentBlob(ctx, hash, "text/html", []byte("different")))
	blob, err = st.GetContentBlob(ctx, hash)
	require.NoError(t, err)
	require.Equal(t, pdf, blob.Content, "first write wins")
}

// TestPruneContentBlobsKeepsAssetReferenced pins the sensitive-evidence
// retention: blobs referenced by an asset attrs body_hash survive the
// prune; once the asset is deleted the blob becomes reclaimable.
func TestPruneContentBlobsKeepsAssetReferenced(t *testing.T) {
	st, ctx := newStore(t)
	pid := "proj-content-prune"
	now := time.Now().UTC()
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: pid, Name: pid, CreatedAt: now}))

	body := []byte("api_key = AKIAIOSFODNN7EXAMPLE")
	hash := asset.ContentHash(body)
	require.NoError(t, st.PutContentBlob(ctx, hash, "text/html", body))
	require.NoError(t, st.UpsertAsset(ctx, &asset.Asset{
		ID: asset.ID(pid, asset.TypeSecret, "AKIAIOSFODNN7EXAMPLE"), ProjectID: pid,
		Type: asset.TypeSecret, Value: "AKIAIOSFODNN7EXAMPLE",
		Attrs: map[string]any{"kind": "aws-access-key-id", "body_hash": hash},
		Tags:  []string{}, Source: "sensitive_scan", FirstSeen: now, LastSeen: now,
	}))

	_, err := st.PruneContentBlobsBefore(ctx, now.Add(time.Minute))
	require.NoError(t, err)
	_, gerr := st.GetContentBlob(ctx, hash)
	require.NoError(t, gerr, "blob referenced by asset.attrs.body_hash must survive the prune")

	// Deleting the asset releases the reference: the blob is reclaimable.
	del, err := st.DeleteAssets(ctx, []string{asset.ID(pid, asset.TypeSecret, "AKIAIOSFODNN7EXAMPLE")})
	require.NoError(t, err)
	require.Equal(t, 1, del)
	_, err = st.PruneContentBlobsBefore(ctx, now.Add(time.Minute))
	require.NoError(t, err)
	_, gerr = st.GetContentBlob(ctx, hash)
	require.True(t, errors.Is(gerr, storage.ErrContentNotFound), "unreferenced blob must be pruned")
}

// TestFindingTriageRejectsCrossProject pins the ownership gate: a triage
// call whose project does not own the asset is rejected in the repo
// transaction — never stored as A-asset/B-project.
func TestFindingTriageRejectsCrossProject(t *testing.T) {
	st, ctx := newStore(t)
	now := time.Now().UTC()
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: "p1", Name: "p1", CreatedAt: now}))
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: "p2", Name: "p2", CreatedAt: now}))
	a := &asset.Asset{
		ID: asset.ID("p1", asset.TypeSubdomain, "x.example.com"), ProjectID: "p1",
		Type: asset.TypeSubdomain, Value: "x.example.com", Attrs: map[string]any{},
		Tags: []string{}, FirstSeen: now, LastSeen: now,
	}
	require.NoError(t, st.UpsertAsset(ctx, a))

	// Foreign project on Set.
	err := st.SetFindingTriage(ctx, &storage.FindingTriage{
		ProjectID: "p2", AssetID: a.ID, Status: "confirmed", Note: "x",
		CreatedAt: now, UpdatedAt: now,
	})
	require.True(t, errors.Is(err, storage.ErrFindingTriageAssetMismatch), "got %v", err)

	// The legitimate project can still triage.
	require.NoError(t, st.SetFindingTriage(ctx, &storage.FindingTriage{
		ProjectID: "p1", AssetID: a.ID, Status: "new",
		CreatedAt: now, UpdatedAt: now,
	}))
}

// TestFindingTriageRejectsMissingAsset: a triage row for a nonexistent
// asset is rejected instead of creating an orphan.
func TestFindingTriageRejectsMissingAsset(t *testing.T) {
	st, ctx := newStore(t)
	now := time.Now().UTC()
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: "p1", Name: "p1", CreatedAt: now}))
	err := st.SetFindingTriage(ctx, &storage.FindingTriage{
		ProjectID: "p1", AssetID: "no-such-asset", Status: "new",
		CreatedAt: now, UpdatedAt: now,
	})
	require.True(t, errors.Is(err, storage.ErrFindingTriageAssetMissing), "got %v", err)
}
