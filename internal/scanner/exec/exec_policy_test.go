package exec_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/exec"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/policy"
)

// A corrupt policy snapshot must fail the job, never silently degrade to an
// empty (relaxed) enforcement boundary (audit P0-4).
func TestCorruptPolicySnapshotFailsJob(t *testing.T) {
	ctx := context.Background()
	inputs, err := json.Marshal([]model.ProbeTarget{{URL: "http://example.com"}})
	require.NoError(t, err)
	job := &model.Job{
		Capability: "http_probe",
		InputKind:  "probe_targets",
		Inputs:     inputs,
		Policy:     json.RawMessage(`{"enforcement": {not-json`),
	}

	prober := &captureProber{}
	e := exec.HTTP(prober, exec.HTTPQuery(policy.ExecutionPolicy{}, policy.HTTPOptions{}))
	err = e.Execute(ctx, job, func(context.Context, asset.Finding) error { return nil })
	require.Error(t, err)
	require.Contains(t, err.Error(), "snapshot")
	require.Empty(t, prober.q.Proxy, "engine must not be reached with a corrupt snapshot")
}
