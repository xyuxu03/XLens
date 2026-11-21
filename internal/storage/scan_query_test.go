package storage_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// TestScanQuerySearchAndStrategy is the regression for the task-list filter
// mismatch: the UI sent search= and strategy= but the handler never read
// them, so both filters were no-ops. This test verifies the storage layer
// honors Search (matches pipeline or target_set name) and Pipelines (the
// strategy filter).
func TestScanQuerySearchAndStrategy(t *testing.T) {
	store := storagetest.Open(t)
	ctx := context.Background()
	now := time.Now().UTC()
	pid := "p-search"
	require.NoError(t, store.CreateProject(ctx, &asset.Project{ID: pid, Name: "search-test", CreatedAt: now}))

	// Two scans with distinct pipelines and target-set names so each filter
	// narrows to exactly one.
	mk := func(suffix, pipeline, tsName string) {
		tsID := "ts-" + suffix
		scanID := "sc-" + suffix
		require.NoError(t, store.CreateTargetSet(ctx, &model.TargetSet{
			ID: tsID, ProjectID: pid, Name: tsName, Origin: "inline", CreatedAt: now,
		}, nil))
		require.NoError(t, store.CreateScan(ctx, &model.Scan{
			ID: scanID, ProjectID: pid, TargetSetID: tsID, Pipeline: pipeline,
			ExecutionMode: model.ExecutionRecipe, Policy: []byte(`{}`),
			Status: model.ScanCompleted, CreatedAt: now,
		}))
	}
	mk("dns", "dns", "dns-targets")
	mk("web", "web", "web-targets")

	// No filter → both scans.
	all, err := store.ListScans(ctx, model.ScanQuery{ProjectID: pid})
	require.NoError(t, err)
	require.Len(t, all, 2)

	// strategy=dns → only the dns scan.
	dnsOnly, err := store.ListScans(ctx, model.ScanQuery{ProjectID: pid, Pipelines: []string{"dns"}})
	require.NoError(t, err)
	require.Len(t, dnsOnly, 1)
	require.Equal(t, "dns", dnsOnly[0].Pipeline)

	// search="web" matches both the web scan's pipeline and its target-set
	// name; the dns scan's pipeline/target-set name contain no "web".
	webHits, err := store.ListScans(ctx, model.ScanQuery{ProjectID: pid, Search: "web"})
	require.NoError(t, err)
	require.Len(t, webHits, 1)
	require.Equal(t, "web", webHits[0].Pipeline)

	// search="targets" matches both target-set names.
	both, err := store.ListScans(ctx, model.ScanQuery{ProjectID: pid, Search: "targets"})
	require.NoError(t, err)
	require.Len(t, both, 2)

	// search="nomatch" → empty.
	none, err := store.ListScans(ctx, model.ScanQuery{ProjectID: pid, Search: "nomatch"})
	require.NoError(t, err)
	require.Empty(t, none)

	// Count honors the same filters.
	dnsCount, err := store.CountScans(ctx, model.ScanQuery{ProjectID: pid, Pipelines: []string{"dns"}})
	require.NoError(t, err)
	require.Equal(t, 1, dnsCount)

	webCount, err := store.CountScans(ctx, model.ScanQuery{ProjectID: pid, Search: "web"})
	require.NoError(t, err)
	require.Equal(t, 1, webCount)
}

// TestScanQuerySearchCaseInsensitive verifies the LIKE match is case-
// insensitive for ASCII pipeline names.
func TestScanQuerySearchCaseInsensitive(t *testing.T) {
	store := storagetest.Open(t)
	ctx := context.Background()
	now := time.Now().UTC()
	pid := "p-ci"
	require.NoError(t, store.CreateProject(ctx, &asset.Project{ID: pid, Name: "ci", CreatedAt: now}))
	suffix := fmt.Sprintf("%d", now.UnixNano())
	tsID := "ts-ci-" + suffix
	require.NoError(t, store.CreateTargetSet(ctx, &model.TargetSet{
		ID: tsID, ProjectID: pid, Name: "CI", Origin: "inline", CreatedAt: now,
	}, nil))
	require.NoError(t, store.CreateScan(ctx, &model.Scan{
		ID: "sc-ci-" + suffix, ProjectID: pid, TargetSetID: tsID, Pipeline: "DNS",
		ExecutionMode: model.ExecutionRecipe, Policy: []byte(`{}`),
		Status: model.ScanCompleted, CreatedAt: now,
	}))

	upper, err := store.ListScans(ctx, model.ScanQuery{ProjectID: pid, Search: "DNS"})
	require.NoError(t, err)
	require.Len(t, upper, 1)

	lower, err := store.ListScans(ctx, model.ScanQuery{ProjectID: pid, Search: "dns"})
	require.NoError(t, err)
	require.Len(t, lower, 1)
}
