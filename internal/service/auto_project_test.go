package service

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/storage"
)

func newServiceTestStore(t *testing.T) *storage.Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	ctx := context.Background()
	require.NoError(t, storage.Migrate(ctx, path))
	db, err := storage.Connect(ctx, path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return storage.NewStore(db)
}

func TestEnsureReconProject(t *testing.T) {
	store := newServiceTestStore(t)
	svc := NewProjectService(store)
	ctx := context.Background()
	id, created, err := svc.EnsureReconProject(ctx, []string{"example.com"})
	require.NoError(t, err)
	require.True(t, created)
	require.NotEmpty(t, id)
	again, createdAgain, err := svc.EnsureReconProject(ctx, []string{"example.com"})
	require.NoError(t, err)
	require.False(t, createdAgain)
	require.Equal(t, id, again)
}
