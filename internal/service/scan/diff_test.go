package scan_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service/scan"
	"github.com/xyuxu/xlens/internal/service/servicetest"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

func TestScanDiffNewAssets(t *testing.T) {
	ctx := context.Background()
	st := storagetest.Open(t)
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: "proj_p", Name: "one"}))
	svc := servicetest.NewScanSvc(st)

	res, err := svc.Create(ctx, scan.CreateScanRequest{
		ProjectID: "proj_p", Strategy: "subdomain", Targets: []string{"example.com"},
	})
	require.NoError(t, err)
	scan := res.Scan

	old := scan.CreatedAt.Add(-time.Hour)
	fresh := scan.CreatedAt.Add(time.Minute)
	require.NoError(t, st.UpsertAsset(ctx, &asset.Asset{ID: "a_old", ProjectID: "proj_p", Type: asset.TypeSubdomain, Value: "old.example.com", FirstSeen: old, LastSeen: old}))
	require.NoError(t, st.UpsertAsset(ctx, &asset.Asset{ID: "a_new", ProjectID: "proj_p", Type: asset.TypeSubdomain, Value: "new.example.com", FirstSeen: fresh, LastSeen: fresh}))
	require.NoError(t, st.UpsertAsset(ctx, &asset.Asset{ID: "a_new2", ProjectID: "proj_p", Type: asset.TypeIP, Value: "203.0.113.9", FirstSeen: fresh, LastSeen: fresh}))
	for _, obs := range []*model.Observation{
		{ID: "o_new", ScanID: scan.ID, SubjectType: asset.TypeSubdomain, SubjectValue: "new.example.com", State: "new", ObservedAt: fresh},
		{ID: "o_new2", ScanID: scan.ID, SubjectType: asset.TypeIP, SubjectValue: "203.0.113.9", State: "new", ObservedAt: fresh},
	} {
		require.NoError(t, st.RecordObservation(ctx, obs))
	}

	diff, err := svc.Diff(ctx, scan.ID)
	require.NoError(t, err)
	require.Equal(t, 2, diff.Total)
	require.Equal(t, 1, diff.ByType["subdomain"])
	require.Equal(t, 1, diff.ByType["ip"])
	require.Len(t, diff.AssetValues(), 2)
	for _, v := range diff.AssetValues() {
		require.NotContains(t, v, "old.example.com")
	}
}
