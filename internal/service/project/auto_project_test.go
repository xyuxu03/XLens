package project

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

func newServiceTestStore(t *testing.T) *storage.Store {
	return storagetest.Open(t)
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
