package planner

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/scanner/pipeline"
	"github.com/xyuxu/xlens/internal/scanner/policy"
)

// Per-stage overrides (ADR 0010): Batch, OnFailure, Options and Execution all
// reach the materialized stage / its policy snapshot.
func TestPlanStageOverrides(t *testing.T) {
	tmpl := &pipeline.Template{Name: "custom", Stages: []pipeline.StageTemplate{
		{
			Name:       "http",
			Capability: pipeline.CapHTTPProbe,
			Inputs:     []pipeline.InputEdge{{From: pipeline.TargetSetSource, Convert: "targets_to_probe_targets"}},
			Batch:      7,
			OnFailure:  "continue",
			Optional:   true,
			Options:    map[string]any{"tech_detect": true},
			Execution:  &pipeline.ExecutionOverride{Concurrency: 9, Timeout: "42s", Retry: 4},
		},
	}}
	plan, err := newPlanner().Plan(Request{
		ProjectID: "p1", Name: "x", Template: tmpl, Preset: "normal",
		Targets:     mustParse(t, "example.com"),
		Enforcement: &policy.Enforcement{Egress: &policy.EgressRules{}},
	})
	require.NoError(t, err)
	require.Len(t, plan.Stages, 1)
	st := plan.Stages[0]
	require.Equal(t, 7, st.Batch, "per-stage batch wins over capability default")
	require.Equal(t, "continue", st.OnFailure)
	require.True(t, st.Optional)

	var snap struct {
		Concurrency int             `json:"concurrency"`
		Retry       int             `json:"retry"`
		Timeout     int64           `json:"timeout"`
		Capability  json.RawMessage `json:"capability"`
	}
	require.NoError(t, json.Unmarshal(st.Policy, &snap))
	require.Equal(t, 9, snap.Concurrency, "execution override")
	require.Equal(t, 4, snap.Retry)
	require.Equal(t, int64(42_000_000_000), snap.Timeout)

	var capOpts struct {
		TechDetect bool `json:"tech_detect"`
	}
	require.NoError(t, json.Unmarshal(snap.Capability, &capOpts))
	require.True(t, capOpts.TechDetect, "stage option override must reach the capability snapshot")
}
