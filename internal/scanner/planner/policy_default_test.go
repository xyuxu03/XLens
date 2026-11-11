package planner

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/scanner/policy"
)

func TestPlanUsesStoredPolicyDefaultBelowRequestOverride(t *testing.T) {
	stored := &policy.ScanPolicy{
		Name: "project-default",
		Execution: map[string]policy.ExecutionPolicy{
			"resolve": {Concurrency: 7, QPS: 25},
		},
	}
	plan, err := newPlanner().Plan(Request{
		ProjectID:     "proj_a",
		Pipeline:      "dns",
		Preset:        policy.PresetNormal,
		Targets:       mustParse(t, "example.com"),
		PolicyDefault: stored,
		Override: &policy.ScanPolicy{Execution: map[string]policy.ExecutionPolicy{
			"resolve": {Concurrency: 9},
		}},
	})
	require.NoError(t, err)
	require.NotNil(t, plan.Scan)

	var effective policy.ScanPolicy
	require.NoError(t, json.Unmarshal(plan.Scan.Policy, &effective))
	require.Equal(t, "project-default", effective.Name)
	require.Equal(t, 9, effective.Execution["resolve"].Concurrency, "request override wins")
	require.Equal(t, 25.0, effective.Execution["resolve"].QPS, "stored default wins over preset")
	require.Equal(t, 30*time.Second, effective.Execution["resolve"].Timeout, "preset fills unspecified fields")
	require.Equal(t, 7, stored.Execution["resolve"].Concurrency, "planning does not mutate the stored layer")
}
