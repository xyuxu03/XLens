package service_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/policy"
	"github.com/xyuxu/xlens/internal/service/orchestration"
	"github.com/xyuxu/xlens/internal/service/platform"
	"github.com/xyuxu/xlens/internal/service/rules"
	"github.com/xyuxu/xlens/internal/service/scan"
	"github.com/xyuxu/xlens/internal/service/servicetest"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

func TestFalsePositiveSuppressesAndRestoresFinding(t *testing.T) {
	ctx := context.Background()
	st := storagetest.Open(t)
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: "proj_p", Name: "one"}))
	now := time.Now()
	require.NoError(t, st.UpsertAsset(ctx, &asset.Asset{
		ID: "v1", ProjectID: "proj_p", Type: asset.TypeVulnerability, Value: "demo@https://app.example.com",
		Attrs:     map[string]any{"template_id": "demo", "matched_url": "https://app.example.com", "severity": "high"},
		FirstSeen: now, LastSeen: now,
	}))
	svc := rules.NewFalsePositiveService(st, st)
	rule := &model.FalsePositive{ProjectID: "proj_p", TemplateID: "demo", Target: "app.example.com", Reason: "test fixture"}
	require.NoError(t, svc.Create(ctx, rule))
	hidden, err := st.ListAssets(ctx, asset.AssetQuery{ProjectID: "proj_p", Types: []asset.Type{asset.TypeVulnerability}})
	require.NoError(t, err)
	require.Empty(t, hidden)
	visible, err := st.ListAssets(ctx, asset.AssetQuery{ProjectID: "proj_p", Types: []asset.Type{asset.TypeVulnerability}, IncludeSuppressed: true})
	require.NoError(t, err)
	require.Len(t, visible, 1)
	rule.Enabled = false
	require.NoError(t, svc.Update(ctx, rule.ID, rule))
	restored, err := st.ListAssets(ctx, asset.AssetQuery{ProjectID: "proj_p", Types: []asset.Type{asset.TypeVulnerability}})
	require.NoError(t, err)
	require.Len(t, restored, 1)
}

func TestCreateScanFromAssetResultSet(t *testing.T) {
	ctx := context.Background()
	st := storagetest.Open(t)
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: "proj_p", Name: "one"}))
	now := time.Now()
	require.NoError(t, st.UpsertAsset(ctx, &asset.Asset{ID: "a1", ProjectID: "proj_p", Type: asset.TypeWebApp, Value: "https://app.example.com", FirstSeen: now, LastSeen: now}))
	svc := servicetest.NewScanSvc(st)
	res, err := svc.Create(ctx, scan.CreateScanRequest{
		ProjectID: "proj_p", Name: "risk", Pipeline: "vulnerability_scan", AssetIDs: []string{"a1"}, Confirm: true,
	})
	require.NoError(t, err)
	require.Equal(t, "vulnerability_scan", res.Scan.Pipeline)
	set, err := st.GetTargetSet(ctx, res.Scan.TargetSetID)
	require.NoError(t, err)
	require.Equal(t, "asset_query", set.Origin)
	targets, err := st.ListTargets(ctx, set.ID, 0, 10)
	require.NoError(t, err)
	require.Len(t, targets, 1)
	require.Equal(t, "https://app.example.com/", targets[0].Value)
	listed, err := svc.List(ctx, model.ScanQuery{ProjectID: "proj_p"})
	require.NoError(t, err)
	require.Equal(t, "risk", listed[0].Name)
	require.Equal(t, []string{"https://app.example.com/"}, listed[0].Targets)
}

func TestRuntimeConfigBlocksTargetsAndSetsExecution(t *testing.T) {
	ctx := context.Background()
	st := storagetest.Open(t)
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: "proj_p", Name: "one"}))
	runtime := platform.NewRuntimeConfigService(st)
	require.NoError(t, runtime.Update(ctx, platform.RuntimeConfig{
		DefaultPreset: "aggressive", Concurrency: 7,
		BlockedDomains: []string{"internal.example.com"}, BlockedCIDRs: []string{"10.0.0.0/8"},
	}))
	svc := servicetest.NewScanSvc(st).WithRuntimeConfig(runtime)
	_, err := svc.Create(ctx, scan.CreateScanRequest{ProjectID: "proj_p", Pipeline: "vulnerability_scan", Targets: []string{"https://internal.example.com"}, Confirm: true})
	require.Error(t, err)
	res, err := svc.Create(ctx, scan.CreateScanRequest{ProjectID: "proj_p", Pipeline: "vulnerability_scan", Targets: []string{"https://app.example.com"}, Confirm: true})
	require.NoError(t, err)
	var snapshot policy.ScanPolicy
	require.NoError(t, json.Unmarshal(res.Scan.Policy, &snapshot))
	require.Equal(t, 7, snapshot.Execution["vuln_scan"].Concurrency)
	require.Equal(t, []string{"internal.example.com"}, snapshot.Enforcement.BlockedDomains)
}

func TestOneShotScheduleDisablesAfterFire(t *testing.T) {
	ctx := context.Background()
	st := storagetest.Open(t)
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: "proj_p", Name: "one"}))
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	ss := servicetest.NewSchedSvc(st, servicetest.NewScanSvc(st), now)
	runAt := now.Add(time.Hour)
	sc, err := ss.Create(ctx, orchestration.CreateScheduleRequest{
		ProjectID: "proj_p", Strategy: "subdomain", Targets: []string{"example.com"}, Kind: "once", RunAt: &runAt,
	})
	require.NoError(t, err)
	require.Equal(t, runAt, *sc.NextRunAt)
	require.NoError(t, ss.Fire(ctx, sc))
	got, err := ss.Get(ctx, sc.ID)
	require.NoError(t, err)
	require.False(t, got.Enabled)
	require.Nil(t, got.NextRunAt)
	require.Equal(t, 1, got.RunCount)
	_, err = ss.SetEnabled(ctx, sc.ID, true)
	require.Error(t, err)
}
