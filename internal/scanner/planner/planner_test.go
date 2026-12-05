package planner

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/adapter/mapcidr"
	"github.com/xyuxu/xlens/internal/recon"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/policy"
	"github.com/xyuxu/xlens/internal/scanner/target"
)

func newPlanner() *Planner {
	return New(mapcidr.New()).WithIDs(func() string { return "id" })
}

func mustParse(t *testing.T, inputs ...string) []*model.Target {
	t.Helper()
	ts, skipped := target.Parse(inputs)
	require.Empty(t, skipped, "unexpected skipped inputs")
	return ts
}

func stageMap(stages []*model.Stage) map[string]*model.Stage {
	m := make(map[string]*model.Stage, len(stages))
	for _, s := range stages {
		m[s.Name] = s
	}
	return m
}

func TestPlanUnknownPipeline(t *testing.T) {
	_, err := newPlanner().Plan(Request{Pipeline: "nope", Preset: "normal", Targets: mustParse(t, "example.com")})
	require.Error(t, err)

	_, err = newPlanner().Plan(Request{Pipeline: "dns", Preset: "normal"})
	require.Error(t, err, "no targets")
}

func TestPlanBatchDomainsFullRecipe(t *testing.T) {
	inputs := make([]string, 0, 10000)
	for i := 0; i < 10000; i++ {
		inputs = append(inputs, fmt.Sprintf("host%d.example.com", i))
	}
	targets := mustParse(t, inputs...)
	require.Len(t, targets, 10000)

	tmpl, err := recon.Template(recon.StrategyFull, false)
	require.NoError(t, err)

	plan, err := newPlanner().Plan(Request{
		ProjectID: "p1", Name: "batch", Template: &tmpl, Preset: "normal", Targets: targets,
	})
	require.NoError(t, err)
	require.False(t, plan.RequiresConfirmation)
	require.NotNil(t, plan.Scan)
	require.Equal(t, model.ScanPending, plan.Scan.Status)
	require.Equal(t, recon.StrategyFull, plan.Scan.Pipeline)
	require.NotEmpty(t, plan.Scan.Policy)
	require.Equal(t, 10000, plan.TargetSet.Count)
	require.Len(t, plan.Stages, len(tmpl.Stages))

	sm := stageMap(plan.Stages)
	require.Equal(t, []string{"subdomain", "brute"}, sm["resolve"].Deps)
	require.Equal(t, []string{"resolve"}, sm["port"].Deps)
	require.Equal(t, []string{"port"}, sm["fingerprint"].Deps)
	require.Equal(t, []string{"port", "archive"}, sm["http"].Deps)
	require.Equal(t, []string{"port"}, sm["tls"].Deps)
	require.Equal(t, []string{"tls"}, sm["san_resolve"].Deps, "SAN expansion is an explicit phase")
	require.Equal(t, []string{"san_resolve"}, sm["san_port"].Deps)
	require.Equal(t, []string{"san_port"}, sm["san_http"].Deps)
	require.Equal(t, []string{"http", "san_http"}, sm["crawl"].Deps)
	require.Equal(t, []string{"crawl", "runtime", "http", "san_http"}, sm["api"].Deps)
	require.Equal(t, 200, sm["resolve"].Batch, "normal preset resolve batch")
	require.Equal(t, 1, sm["port"].Batch)
	require.True(t, sm["crawl"].Optional)
	require.Equal(t, plan.Scan.ID, sm["port"].ScanID)
	require.NotEmpty(t, sm["port"].Policy)
}

func TestPlanPersistsRecipeModeAndOrdinals(t *testing.T) {
	plan, err := newPlanner().Plan(Request{
		ProjectID: "p1", Pipeline: "service_scan", Preset: "normal",
		Targets: mustParse(t, "192.0.2.1"),
	})
	require.NoError(t, err)
	for i, st := range plan.Stages {
		require.Equal(t, i+1, st.Ordinal)
	}
}

func TestPlanCIDRServiceScan(t *testing.T) {
	targets := mustParse(t, "192.168.1.0/24")
	plan, err := newPlanner().Plan(Request{
		ProjectID: "p1", Pipeline: "service_scan", Preset: "normal", Targets: targets,
		Override: &policy.ScanPolicy{
			Capability: policy.CapabilityOptions{Port: policy.PortOptions{Ports: "22,80,443,8080"}},
		},
	})
	require.NoError(t, err)
	require.False(t, plan.RequiresConfirmation)
	require.Equal(t, int64(256), plan.Estimate.Addresses)
	require.Equal(t, 1, plan.Estimate.Targets)
	// port → fingerprint → brute (optional) → http → tls
	require.Len(t, plan.Stages, 5)
	require.Equal(t, 1, plan.TargetSet.Count)
	require.Equal(t, "192.168.1.0/24", plan.Targets[0].Value)

	sm := stageMap(plan.Stages)
	require.Equal(t, []string{"port"}, sm["fingerprint"].Deps)
	require.Equal(t, []string{"fingerprint"}, sm["brute"].Deps)
	require.True(t, sm["brute"].Optional, "brute is opt-in and auto-skipped without an executor")
	require.Equal(t, []string{"port"}, sm["http"].Deps)
	require.Equal(t, []string{"port"}, sm["tls"].Deps)
}

func TestPlanCIDRExceedsBudgetThenConfirm(t *testing.T) {
	targets := mustParse(t, "10.0.0.0/8")
	pl := newPlanner()

	plan, err := pl.Plan(Request{ProjectID: "p1", Pipeline: "port_scan", Preset: "normal", Targets: targets})
	require.NoError(t, err)
	require.True(t, plan.RequiresConfirmation)
	require.True(t, plan.Estimate.Exceeds)
	require.Nil(t, plan.Scan, "no scan may be created before confirmation")
	require.Nil(t, plan.TargetSet)
	require.Equal(t, int64(16777216), plan.Estimate.Addresses)
	require.Equal(t, 256, plan.Estimate.Targets, "/8 sharded into 256 /16 shards")

	confirmed, err := pl.Plan(Request{ProjectID: "p1", Pipeline: "port_scan", Preset: "normal", Targets: targets, Confirm: true})
	require.NoError(t, err)
	require.False(t, confirmed.RequiresConfirmation)
	require.NotNil(t, confirmed.Scan)
	require.Len(t, confirmed.Targets, 256)
	require.Equal(t, 256, confirmed.TargetSet.Count)
	for _, tg := range confirmed.Targets {
		require.Equal(t, model.TargetCIDR, tg.Type)
		require.Equal(t, "10.0.0.0/8", tg.ExpandedFrom)
	}
}

func TestPlanASNRequiresResolution(t *testing.T) {
	targets := mustParse(t, "AS15169")
	pl := newPlanner()

	plan, err := pl.Plan(Request{ProjectID: "p1", Pipeline: "dns", Preset: "normal", Targets: targets})
	require.NoError(t, err)
	require.True(t, plan.RequiresConfirmation)
	require.True(t, plan.Estimate.RequiresASN)
	require.Nil(t, plan.Scan)

	confirmed, err := pl.Plan(Request{ProjectID: "p1", Pipeline: "dns", Preset: "normal", Targets: targets, Confirm: true})
	require.NoError(t, err)
	require.NotNil(t, confirmed.Scan)
	require.Len(t, confirmed.Targets, 1)
	require.Equal(t, model.TargetASN, confirmed.Targets[0].Type)
}

func TestPlanIPRangeExpandsToCIDRShards(t *testing.T) {
	targets := mustParse(t, "1.1.1.1-1.1.1.254")
	plan, err := newPlanner().Plan(Request{ProjectID: "p1", Pipeline: "port_scan", Preset: "normal", Targets: targets})
	require.NoError(t, err)
	require.False(t, plan.RequiresConfirmation)
	require.Equal(t, int64(254), plan.Estimate.Addresses)
	require.NotEmpty(t, plan.Targets)
	for _, tg := range plan.Targets {
		require.Equal(t, model.TargetCIDR, tg.Type)
		require.Equal(t, "1.1.1.1-1.1.1.254", tg.ExpandedFrom)
	}
}

func TestPlanRejectsUnknownCapabilityInPolicy(t *testing.T) {
	_, err := newPlanner().Plan(Request{
		Pipeline: "dns", Preset: "normal", Targets: mustParse(t, "example.com"),
		Override: &policy.ScanPolicy{Execution: map[string]policy.ExecutionPolicy{"whatever": {Concurrency: 1}}},
	})
	require.Error(t, err)
}
