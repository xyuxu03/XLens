package project

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

func TestDuplicateProjectNameReturnsConflict(t *testing.T) {
	store := newServiceTestStore(t)
	svc := NewProjectService(store)
	_, err := svc.Create(context.Background(), CreateProjectRequest{Name: "duplicate"})
	require.NoError(t, err)
	_, err = svc.Create(context.Background(), CreateProjectRequest{Name: "duplicate"})
	require.ErrorIs(t, err, model.ErrConflict)
}

func TestDeleteAtomicallyGuardsActiveScansAndDetachesChannels(t *testing.T) {
	store := newServiceTestStore(t)
	ctx := context.Background()
	require.NoError(t, store.CreateProject(ctx, &asset.Project{ID: "proj_delete", Name: "delete", CreatedAt: time.Now()}))
	require.NoError(t, store.CreateChannel(ctx, &model.NotificationChannel{
		ID: "ntf_delete", Name: "delete", Kind: "webhook", ProjectID: "proj_delete",
		Config: map[string]any{"url": "https://example.com"}, Events: []string{"scan_completed"}, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}))
	var cleanup atomic.Int32
	svc := NewProjectService(store).WithDeleteGuards(store, store).WithDeleteCleanup(func(context.Context, string) {
		cleanup.Add(1)
	})

	now := time.Now()
	require.NoError(t, store.CreateScanAggregate(ctx,
		&model.TargetSet{ID: "ts_delete", ProjectID: "proj_delete", CreatedAt: now}, nil,
		&model.Scan{ID: "scan_delete", ProjectID: "proj_delete", TargetSetID: "ts_delete", Pipeline: "dns", Status: model.ScanPending, CreatedAt: now}, nil,
	))
	err := svc.Delete(ctx, "proj_delete")
	require.ErrorIs(t, err, model.ErrInvalidState)
	require.Zero(t, cleanup.Load(), "rejected delete must not remove external artifacts")

	require.NoError(t, store.UpdateScanStatus(ctx, "scan_delete", model.ScanCancelled, ""))
	require.NoError(t, svc.Delete(ctx, "proj_delete"))
	require.Equal(t, int32(1), cleanup.Load())
	ch, err := store.GetChannel(ctx, "ntf_delete")
	require.NoError(t, err)
	require.Empty(t, ch.ProjectID)
}

func TestConcurrentProjectDeleteAndScanCreateAreLinearizable(t *testing.T) {
	store := newServiceTestStore(t)
	ctx := context.Background()
	require.NoError(t, store.CreateProject(ctx, &asset.Project{ID: "proj_race", Name: "race", CreatedAt: time.Now()}))
	svc := NewProjectService(store).WithDeleteGuards(store, store)
	now := time.Now()
	start := make(chan struct{})
	createResult := make(chan error, 1)
	deleteResult := make(chan error, 1)
	go func() {
		<-start
		createResult <- store.CreateScanAggregate(ctx,
			&model.TargetSet{ID: "ts_race", ProjectID: "proj_race", CreatedAt: now}, nil,
			&model.Scan{ID: "scan_race", ProjectID: "proj_race", TargetSetID: "ts_race", Pipeline: "dns", Status: model.ScanPending, CreatedAt: now}, nil,
		)
	}()
	go func() {
		<-start
		deleteResult <- svc.Delete(ctx, "proj_race")
	}()
	close(start)
	createErr := <-createResult
	deleteErr := <-deleteResult

	switch {
	case createErr == nil && errors.Is(deleteErr, model.ErrInvalidState):
		_, err := store.GetScan(ctx, "scan_race")
		require.NoError(t, err)
		_, err = store.GetProject(ctx, "proj_race")
		require.NoError(t, err)
	case createErr != nil && deleteErr == nil:
		_, err := store.GetProject(ctx, "proj_race")
		require.ErrorIs(t, err, model.ErrNotFound)
		_, err = store.GetScan(ctx, "scan_race")
		require.ErrorIs(t, err, model.ErrNotFound)
	default:
		t.Fatalf("non-linearizable outcome: create=%v delete=%v", createErr, deleteErr)
	}
}
