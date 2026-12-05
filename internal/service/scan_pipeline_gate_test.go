package service_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/service/scan"
	"github.com/xyuxu/xlens/internal/service/servicetest"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// TestCreateScanPipelineMustBeBuiltin pins the fixed-recipe-only scan entry:
// a Pipeline name must be one of the built-in templates. Custom pipelines
// (ADR 0010) were removed together with the mutable-DAG executor, so a stored
// or invented pipeline name must be rejected at the door instead of
// resolving to an arbitrary stage graph.
func TestCreateScanPipelineMustBeBuiltin(t *testing.T) {
	ctx := context.Background()
	st := storagetest.Open(t)
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: "proj_p", Name: "one"}))
	svc := servicetest.NewScanSvc(st)

	// Deleted legacy multi-stage template names must stay rejected at the
	// door together with invented/custom pipeline names.
	for _, name := range []string{"my-recon", "custom", "pl_123", "full_recon", "web_discovery", "api_discovery", "api_discovery_full", "discovery"} {
		_, err := svc.Create(ctx, scan.CreateScanRequest{
			ProjectID: "proj_p", Pipeline: name, Targets: []string{"example.com"}, Preset: "normal",
		})
		require.Error(t, err, "pipeline %q must be rejected", name)
		require.Contains(t, err.Error(), "unknown pipeline")
	}

	// Built-in templates and fixed strategies keep working.
	res, err := svc.Create(ctx, scan.CreateScanRequest{
		ProjectID: "proj_p", Pipeline: "dns", Targets: []string{"example.com"}, Preset: "normal",
	})
	require.NoError(t, err)
	require.Equal(t, "dns", res.Scan.Pipeline)

	// The fixed on-demand api_extract pipeline is a product entry point. It
	// accepts explicit URL targets only (the converter drops non-URL targets)
	// and keeps the legacy secret sink disabled.
	res, err = svc.Create(ctx, scan.CreateScanRequest{
		ProjectID: "proj_p", Pipeline: "api_extract", Targets: []string{"https://app.example.test/static/app.js"}, Preset: "normal",
	})
	require.NoError(t, err)
	require.Equal(t, "api_extract", res.Scan.Pipeline)

	res, err = svc.Create(ctx, scan.CreateScanRequest{
		ProjectID: "proj_p", Strategy: "vuln", Targets: []string{"example.com"},
	})
	require.NoError(t, err, "vuln is a fixed recipe now")
	require.Equal(t, "vuln", res.Scan.Pipeline)

	// The vuln strategy keeps its nuclei controls: params tags/severities and
	// the dast switch still apply (no feedback rounds to tune anymore).
	res, err = svc.Create(ctx, scan.CreateScanRequest{
		ProjectID: "proj_p", Strategy: "vuln",
		Targets: []string{"example.com"},
		Params:  []byte(`{"tags":["cve"],"severities":["critical"],"dast":true}`),
	})
	require.NoError(t, err)
	require.Contains(t, string(res.Scan.Policy), `"vuln_scan"`, "vuln capability options ride the policy snapshot")

	// Legacy feedback params are rejected loudly instead of silently ignored.
	_, err = svc.Create(ctx, scan.CreateScanRequest{
		ProjectID: "proj_p", Strategy: "vuln",
		Targets: []string{"example.com"},
		Params:  []byte(`{"max_rounds":3}`),
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "max_rounds")
}
