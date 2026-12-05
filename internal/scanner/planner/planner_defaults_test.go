package planner

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/scanner/pipeline"
	"github.com/xyuxu/xlens/internal/scanner/policy"
)

// TestFillExecutionDefaults covers the gap that made stages unbounded: the
// curated presets define nine capabilities, so api_extract / asn_resolve —
// and every capability under the custom preset — carried
// Timeout=0 (no job deadline) and BatchSize=0 (one giant job per stage).
func TestFillExecutionDefaults(t *testing.T) {
	pol := &policy.ScanPolicy{Execution: map[string]policy.ExecutionPolicy{
		"resolve": {Concurrency: 200, Timeout: 5 * time.Second},
	}}
	tmpl := pipeline.Template{Stages: []pipeline.StageTemplate{
		{Name: "resolve", Capability: pipeline.CapResolve},
		{Name: "api", Capability: pipeline.CapAPIExtract},
	}}

	fillExecutionDefaults(pol, tmpl)

	require.Equal(t, 200, pol.Execution["resolve"].Concurrency, "an existing preset entry is untouched")
	require.Equal(t, 5*time.Second, pol.Execution["resolve"].Timeout)

	got, ok := pol.Execution["api_extract"]
	require.True(t, ok, "a capability missing from the preset gets a default")
	require.Greater(t, got.Timeout, time.Duration(0), "the default must bound the job")
	require.Greater(t, got.BatchSize, 0, "the default must bound the stage job size")
}

// TestFillExecutionDefaultsOnEmptyPolicy is the custom-preset case: no
// Execution map at all, every stage must still end up bounded.
func TestFillExecutionDefaultsOnEmptyPolicy(t *testing.T) {
	pol := &policy.ScanPolicy{} // custom preset: no Execution entries
	tmpl := pipeline.Template{Stages: []pipeline.StageTemplate{
		{Name: "sub", Capability: pipeline.CapSubdomain},
		{Name: "res", Capability: pipeline.CapResolve},
	}}

	fillExecutionDefaults(pol, tmpl)

	require.Len(t, pol.Execution, 2)
	for _, name := range []string{"subdomain", "resolve"} {
		require.Greater(t, pol.Execution[name].Timeout, time.Duration(0), name)
	}
}

// TestPlanAPIExtractPipeline pins the fixed on-demand collection entry: the
// planner accepts only the built-in api_extract template, stamps the target
// converter into the stage, and overlays secrets=false on the stage snapshot.
func TestPlanAPIExtractPipeline(t *testing.T) {
	p := newPlanner()
	plan, err := p.Plan(Request{
		ProjectID: "proj_test",
		Targets:   mustParse(t, "https://app.example.test/static/app.js"),
		Preset:    policy.PresetNormal,
		Pipeline:  "api_extract",
	})
	require.NoError(t, err)
	require.Equal(t, "api_extract", plan.Scan.Pipeline)
	require.Len(t, plan.Stages, 1)

	st := plan.Stages[0]
	require.Equal(t, pipeline.CapAPIExtract, st.Capability)
	require.Len(t, st.Inputs, 1)
	require.Equal(t, pipeline.TargetSetSource, st.Inputs[0].From)
	require.Equal(t, "targets_to_crawl_records", st.Inputs[0].Convert)

	var snap struct {
		Timeout    time.Duration  `json:"timeout"`
		Capability map[string]any `json:"capability"`
	}
	require.NoError(t, json.Unmarshal(st.Policy, &snap))
	require.Greater(t, snap.Timeout, time.Duration(0), "the fixed pipeline gets a bounded execution policy")
	require.Equal(t, false, snap.Capability["secrets"], "on-demand extraction must not double-mine secrets")
}

// TestPlanStampsAuthIntoStageSnapshot: project auth material rides every stage
// snapshot so executors can inject headers/cookies into web-facing engines.
func TestPlanStampsAuthIntoStageSnapshot(t *testing.T) {
	p := newPlanner()
	plan, err := p.Plan(Request{
		ProjectID: "proj_test",
		Targets:   mustParse(t, "example.com"),
		Preset:    policy.PresetNormal,
		Pipeline:  "http_probe",
		Auth:      policy.AuthOptions{Headers: map[string]string{"X-API-Key": "abc"}, Cookies: "session=1"},
	})
	require.NoError(t, err)
	require.NotEmpty(t, plan.Stages)

	for _, st := range plan.Stages {
		var snap struct {
			Auth *policy.AuthOptions `json:"auth"`
		}
		require.NoError(t, json.Unmarshal(st.Policy, &snap))
		require.NotNil(t, snap.Auth, "stage %s carries auth", st.Name)
		require.Equal(t, "session=1", snap.Auth.Cookies)
		require.Equal(t, "abc", snap.Auth.Headers["X-API-Key"])
	}
}

// TestPlanWithoutAuthHasNoAuthKey: no auth configured → the snapshot stays
// clean (no empty auth object).
func TestPlanWithoutAuthHasNoAuthKey(t *testing.T) {
	p := newPlanner()
	plan, err := p.Plan(Request{
		ProjectID: "proj_test",
		Targets:   mustParse(t, "example.com"),
		Preset:    policy.PresetNormal,
		Pipeline:  "http_probe",
	})
	require.NoError(t, err)
	for _, st := range plan.Stages {
		var raw map[string]any
		require.NoError(t, json.Unmarshal(st.Policy, &raw))
		require.NotContains(t, raw, "auth", "stage %s must not carry an empty auth key", st.Name)
	}
}
func TestPlanFillsDefaultsForUncoveredCapabilities(t *testing.T) {
	p := newPlanner()
	// A fixed recipe stage pair the curated presets do not cover
	// (crawl + api_extract) under the custom preset.
	tmpl := pipeline.Template{Name: "uncovered_pair", Stages: []pipeline.StageTemplate{
		{Name: "crawl", Capability: pipeline.CapCrawl, Inputs: []pipeline.InputEdge{{From: pipeline.TargetSetSource, Convert: "targets_to_crawl_roots"}}},
		{Name: "api", Capability: pipeline.CapAPIExtract, Inputs: []pipeline.InputEdge{{From: "crawl"}}},
	}}
	plan, err := p.Plan(Request{
		ProjectID: "proj_test",
		Targets:   mustParse(t, "example.com"),
		Preset:    policy.PresetCustom, // no Execution map at all
		Template:  &tmpl,
	})
	require.NoError(t, err)
	require.NotEmpty(t, plan.Stages)
	for _, st := range plan.Stages {
		var snap struct {
			Timeout time.Duration `json:"timeout"`
		}
		require.NoError(t, json.Unmarshal(st.Policy, &snap), "stage %s snapshot", st.Name)
		require.Greater(t, snap.Timeout, time.Duration(0),
			"stage %s must carry a bounded timeout even under the custom preset", st.Name)
	}
}
