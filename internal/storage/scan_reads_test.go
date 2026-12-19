package storage_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// TestScanListStableOrder pins the (created_at DESC, seq DESC) total order:
// scans created in the same instant must page by seq, never revisit/skip a row.
func TestScanListStableOrder(t *testing.T) {
	store := storagetest.Open(t)
	ctx := context.Background()
	created := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	require.NoError(t, store.CreateProject(ctx, &asset.Project{ID: "p-order", Name: "order", CreatedAt: created}))

	var want []int
	for i := 0; i < 5; i++ {
		tsID := "ts-order-" + itoaTest(i)
		require.NoError(t, store.CreateTargetSet(ctx, &model.TargetSet{
			ID: tsID, ProjectID: "p-order", Name: tsID, Origin: "inline", CreatedAt: created,
		}, nil))
		sc := &model.Scan{
			ID: "sc-order-" + itoaTest(i), ProjectID: "p-order", TargetSetID: tsID,
			Pipeline: "dns", Status: model.ScanCompleted, CreatedAt: created,
		}
		require.NoError(t, store.CreateScan(ctx, sc))
		want = append(want, sc.Seq)
	}
	// Newest seq first when created_at ties.
	for i, j := 0, len(want)-1; i < j; i, j = i+1, j-1 {
		want[i], want[j] = want[j], want[i]
	}
	items, err := store.ListScans(ctx, model.ScanQuery{ProjectID: "p-order"})
	require.NoError(t, err)
	require.Len(t, items, 5)
	for i, sc := range items {
		require.Equal(t, want[i], sc.Seq, "stable seq DESC ordering")
	}
}

func TestEventWindowStorageBounds(t *testing.T) {
	store := storagetest.Open(t)
	ctx := context.Background()
	storagetest.SeedProject(t, store, "p-events")
	storagetest.SeedScan(t, store, "p-events", "sc-events")
	storagetest.SeedScan(t, store, "p-events", "sc-other")

	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var seqs []int64
	for i := 0; i < 5; i++ {
		seq, err := store.AppendEvent(ctx, &model.ScanEvent{
			ScanID: "sc-events", Type: "progress", CreatedAt: base.Add(time.Duration(i) * time.Second),
		})
		require.NoError(t, err)
		seqs = append(seqs, seq)
	}
	// A different scan's event must not affect the boundary checks.
	_, err := store.AppendEvent(ctx, &model.ScanEvent{ScanID: "sc-other", Type: "progress", CreatedAt: base})
	require.NoError(t, err)

	// Newest page (seq DESC, limit 2), then the caller reverses it.
	page, err := store.ListEventWindow(ctx, "sc-events", 0, 0, 2)
	require.NoError(t, err)
	require.Len(t, page, 2)
	require.Equal(t, seqs[4], page[0].Seq)
	require.Equal(t, seqs[3], page[1].Seq)

	// before: exclusive.
	before, err := store.ListEventWindow(ctx, "sc-events", seqs[3], 0, 2)
	require.NoError(t, err)
	require.Len(t, before, 2)
	require.Equal(t, seqs[2], before[0].Seq)

	// after: exclusive, oldest-first.
	after, err := store.ListEventWindow(ctx, "sc-events", 0, seqs[2], 2)
	require.NoError(t, err)
	require.Len(t, after, 2)
	require.Equal(t, seqs[3], after[0].Seq)
	require.Equal(t, seqs[4], after[1].Seq)

	older, err := store.HasEventBefore(ctx, "sc-events", seqs[0])
	require.NoError(t, err)
	require.False(t, older)
	older, err = store.HasEventBefore(ctx, "sc-events", seqs[2])
	require.NoError(t, err)
	require.True(t, older)
	newer, err := store.HasEventAfter(ctx, "sc-events", seqs[4])
	require.NoError(t, err)
	require.False(t, newer, "the boundary check is scan-scoped, not global")
	newer, err = store.HasEventAfter(ctx, "sc-events", seqs[1])
	require.NoError(t, err)
	require.True(t, newer)
}

func TestCountObservationsAndStageSummaryProjection(t *testing.T) {
	store := storagetest.Open(t)
	ctx := context.Background()
	now := time.Now().UTC()
	require.NoError(t, store.CreateProject(ctx, &asset.Project{ID: "p-obs", Name: "obs", CreatedAt: now}))
	require.NoError(t, store.CreateTargetSet(ctx, &model.TargetSet{
		ID: "ts-obs", ProjectID: "p-obs", Name: "ts-obs", Origin: "inline", CreatedAt: now,
	}, nil))
	require.NoError(t, store.CreateScan(ctx, &model.Scan{
		ID: "sc-obs", ProjectID: "p-obs", TargetSetID: "ts-obs", Pipeline: "dns",
		Status: model.ScanCompleted, CreatedAt: now,
	}))
	require.NoError(t, store.CreateStage(ctx, &model.Stage{
		ID: "st-obs", ScanID: "sc-obs", Name: "resolve", Capability: "resolve",
		Status: model.StageDone, Policy: []byte(`{"secret":"SENTINEL"}`), CreatedAt: now,
	}))
	for i := 0; i < 3; i++ {
		// Distinct state values: RecordObservation merges rows that share
		// (scan_id, stage_id, subject_type, subject_value, state).
		require.NoError(t, store.RecordObservation(ctx, &model.Observation{
			ID: "o-" + itoaTest(i), ScanID: "sc-obs", Capability: "resolve",
			SubjectType: asset.TypeSubdomain, SubjectValue: "www.example.com",
			State: "alive-" + itoaTest(i), ObservedAt: now.Add(time.Duration(i) * time.Minute),
		}))
	}

	count, err := store.CountObservations(ctx, model.ObservationQuery{ScanID: "sc-obs"})
	require.NoError(t, err)
	require.Equal(t, 3, count)
	secretCount, err := store.CountObservations(ctx, model.ObservationQuery{ScanID: "sc-obs", SubjectType: "secret"})
	require.NoError(t, err)
	require.Equal(t, 0, secretCount)

	stages, err := store.ListStageSummaries(ctx, "sc-obs")
	require.NoError(t, err)
	require.Len(t, stages, 1)
	require.Nil(t, stages[0].Policy, "the summary projection must not read the policy snapshot")
}
