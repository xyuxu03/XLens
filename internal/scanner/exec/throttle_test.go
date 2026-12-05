package exec_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability/capabilitytest"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/exec"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/policy"
	"github.com/xyuxu/xlens/internal/scanner/rate"
)

// TestHTTPThrottleUsesHostnameBucket: several paths on one host must share a
// single per-host throttle bucket. Throttling on the full URL derived one
// group per path, silently defeating per-host and per-group limits.
func TestHTTPThrottleUsesHostnameBucket(t *testing.T) {
	ctl := rate.New(rate.Config{
		PerHost: map[rate.Class]rate.Rate{rate.ClassQPS: {PerSecond: 1000}},
	})
	defer ctl.Close()

	e := exec.HTTP(&capabilitytest.FakeHTTPProber{}, exec.HTTPQuery(policy.ExecutionPolicy{}, policy.HTTPOptions{})).
		WithRate(ctl, rate.ClassQPS)
	job := &model.Job{
		ScanID:     "s1",
		StageID:    "st-s1",
		Capability: "http_probe",
		Inputs: mustJSON(t, []model.ProbeTarget{
			{URL: "http://example.com/a"},
			{URL: "http://example.com/b"},
			{URL: "http://example.com/c"},
		}),
		Policy: json.RawMessage(`{"enforcement":{"egress":{"deny_private":false,"deny_metadata":true}}}`),
	}

	require.NoError(t, e.Execute(context.Background(), job, func(context.Context, asset.Finding) error { return nil }))
	require.Equal(t, 1, ctl.Buckets(), "all paths on one host must share one per-host bucket")
}
