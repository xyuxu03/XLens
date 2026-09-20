package policy

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPresetReturnsCopy(t *testing.T) {
	p, err := Preset(PresetNormal)
	require.NoError(t, err)
	require.Equal(t, PresetNormal, p.Name)
	require.Equal(t, 200, p.Execution["resolve"].Concurrency)

	p.Execution["resolve"] = ExecutionPolicy{Concurrency: 1}
	again, err := Preset(PresetNormal)
	require.NoError(t, err)
	require.Equal(t, 200, again.Execution["resolve"].Concurrency, "preset must not be mutated")

	_, err = Preset("nope")
	require.Error(t, err)
}

func TestResolvePrecedence(t *testing.T) {
	// preset normal → pipeline default (crawl depth) → request override (resolve concurrency).
	pipelineDefault := &ScanPolicy{
		Capability: CapabilityOptions{Crawl: CrawlOptions{Depth: 5}},
	}
	override := &ScanPolicy{
		Name:      "custom-run",
		Execution: map[string]ExecutionPolicy{"resolve": {Concurrency: 777}},
	}
	got, err := Resolve(PresetNormal, pipelineDefault, override)
	require.NoError(t, err)
	require.Equal(t, "custom-run", got.Name)
	require.Equal(t, 777, got.Execution["resolve"].Concurrency, "override wins")
	require.Equal(t, 5, got.Capability.Crawl.Depth, "pipeline default applied")
	require.Equal(t, 1000.0, got.Execution["resolve"].QPS, "preset field inherited")
	require.Equal(t, 2000, got.Execution["port_scan"].PPS)
	require.Equal(t, 20, got.Execution["port_scan"].Concurrency)
}

func TestResolveCustomPresetIsEmptyBase(t *testing.T) {
	p, err := Resolve(PresetCustom, nil, &ScanPolicy{Execution: map[string]ExecutionPolicy{"resolve": {Concurrency: 10}}})
	require.NoError(t, err)
	require.Equal(t, 10, p.Execution["resolve"].Concurrency)
	require.Equal(t, ScopeStrict, p.Target.ScopeEnforcement)
}

func TestResolveUnknownPreset(t *testing.T) {
	_, err := Resolve("turbo", nil, nil)
	require.Error(t, err)
}

func TestValidate(t *testing.T) {
	bad := []*ScanPolicy{
		{Target: TargetPolicy{ScopeEnforcement: "loose"}},
		{Pipeline: PipelineOptions{PauseMode: "stop"}},
		{Execution: map[string]ExecutionPolicy{"resolve": {Concurrency: -1}}},
		{Execution: map[string]ExecutionPolicy{"resolve": {QPS: -1}}},
		{Target: TargetPolicy{ExpansionBudget: ExpansionBudget{MaxAddresses: -1}}},
	}
	for i, p := range bad {
		require.Error(t, p.Validate(), "case %d", i)
	}
	require.NoError(t, (&ScanPolicy{Target: TargetPolicy{ScopeEnforcement: ScopeDetect}}).Validate())
	require.NoError(t, (&ScanPolicy{Pipeline: PipelineOptions{PauseMode: PauseDrain}}).Validate())
}

func TestSnapshotRoundTrip(t *testing.T) {
	p, err := Preset(PresetAggressive)
	require.NoError(t, err)
	raw, err := p.Snapshot()
	require.NoError(t, err)
	var back ScanPolicy
	require.NoError(t, json.Unmarshal(raw, &back))
	require.Equal(t, p.Name, back.Name)
	require.Equal(t, p.Execution["port_scan"].PPS, back.Execution["port_scan"].PPS)
	require.Equal(t, p.Target.ScopeEnforcement, back.Target.ScopeEnforcement)
}
