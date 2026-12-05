package finding_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/service/finding"
	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// newFixture returns the finding service plus a small repo handle for the
// content-blob seeding the seam test needs (PutContentBlob is repo-side).
func newFixture(t *testing.T) (*finding.Service, *storage.FindingRepo, context.Context) {
	t.Helper()
	store, db := storagetest.OpenWithDB(t)
	ctx := context.Background()
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	require.NoError(t, store.CreateProject(ctx, &asset.Project{
		ID: "p1", Name: "p1", CreatedAt: now,
	}))
	require.NoError(t, store.UpsertAsset(ctx, &asset.Asset{
		ID: "a1", ProjectID: "p1", Type: asset.TypeDomain, Value: "example.com",
		Attrs: map[string]any{}, Tags: []string{}, FirstSeen: now, LastSeen: now,
	}))
	repo := storage.NewFindingRepo(db)
	return finding.New(repo), repo, ctx
}

func TestFindingTriageManualStateRoundTrip(t *testing.T) {
	svc, _, ctx := newFixture(t)
	confirmed, err := svc.SetTriage(ctx, "p1", "a1", finding.TriageConfirmed, "looks real", "alice")
	require.NoError(t, err)
	require.Equal(t, finding.TriageConfirmed, confirmed.Status)
	require.Equal(t, "alice", confirmed.UpdatedBy)

	// The verdict survives a subsequent read (re-scans never reset it: the
	// row only changes through SetTriage).
	got, err := svc.GetTriage(ctx, "p1", "a1")
	require.NoError(t, err)
	require.Equal(t, finding.TriageConfirmed, got.Status)
	require.Equal(t, "looks real", got.Note)

	_, err = svc.SetTriage(ctx, "p1", "a1", "bogus", "", "")
	require.ErrorIs(t, err, finding.ErrInvalidTriageStatus)

	list, err := svc.ListTriage(ctx, "p1", finding.TriageConfirmed, 10, 0)
	require.NoError(t, err)
	require.Len(t, list, 1)
	count, err := svc.CountTriage(ctx, "p1", finding.TriageConfirmed)
	require.NoError(t, err)
	require.Equal(t, 1, count)

	_, err = svc.GetTriage(ctx, "p2", "a1")
	require.ErrorIs(t, err, finding.ErrTriageNotFound)
}

// TestGetContentBlobSeam pins the shared content-blob reader: raw bytes (PDF
// included) survive untouched, and missing/blank hashes are the service
// not-found sentinel (never a silent empty body).
func TestGetContentBlobSeam(t *testing.T) {
	svc, repo, ctx := newFixture(t)
	body := append([]byte("%PDF-1.4\n"), 0x00, 0x01, 0xFF, 0xFE)
	hash := asset.ContentHash(body)
	require.NoError(t, repo.PutContentBlob(ctx, hash, "application/pdf", body))

	blob, err := svc.GetContentBlob(ctx, hash)
	require.NoError(t, err)
	require.Equal(t, hash, blob.Hash)
	require.Equal(t, body, blob.Body, "raw bytes must survive the seam")
	require.Equal(t, "application/pdf", blob.ContentType)
	require.Equal(t, int64(len(body)), blob.Size)

	for _, missing := range []string{"", "  ", "no-such-hash"} {
		_, err = svc.GetContentBlob(ctx, missing)
		require.ErrorIs(t, err, finding.ErrContentNotFound, missing)
	}
}
