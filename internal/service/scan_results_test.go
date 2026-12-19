package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/service/servicetest"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// The observation timeline proves scan membership, but equally named assets
// may exist in several projects. Results and summary must retain the scan's
// project boundary when joining those observations to shared assets.
func TestScanResultsAndSummaryStayWithinProject(t *testing.T) {
	ctx := context.Background()
	st := storagetest.Open(t)
	scans := servicetest.NewScanSvc(st)
	scanID := servicetest.SeedReportFixtures(t, st)

	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: "proj_other", Name: "other"}))
	now := time.Now()
	require.NoError(t, st.UpsertAsset(ctx, &asset.Asset{
		ID: "a-other", ProjectID: "proj_other", Type: asset.TypeSubdomain, Value: "www.example.com",
		SourceScanID: "scan_unrelated", FirstSeen: now, LastSeen: now,
	}))

	results, err := scans.Results(ctx, scanID, "subdomain", 100, 0, true, true)
	require.NoError(t, err)
	require.Equal(t, 1, results.Total)
	require.Len(t, results.Assets, 1)
	require.Equal(t, "proj_p", results.Assets[0].ProjectID)

	summary, err := scans.Summary(ctx, scanID)
	require.NoError(t, err)
	require.Equal(t, map[string]int{"subdomain": 1, "ip": 1}, summary.AssetCounts)
}
