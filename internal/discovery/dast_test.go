package discovery

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/scanner/pipeline"
)

// TestVulnStrategyDastFeedsParameterizedURLs: with enable_dast the vuln
// strategy gains a crawl stage and routes crawl-discovered URLs (which carry
// query params) into the vuln stage, so DAST/fuzzing has parameters to fiddle
// with. Without it the strategy stays exactly as before.
func TestVulnStrategyDastFeedsParameterizedURLs(t *testing.T) {
	noDast, err := Template("vuln", Params{})
	require.NoError(t, err)
	require.False(t, hasStage(noDast, "crawl"), "no crawl stage by default")

	tmpl, err := Template("vuln", Params{Dast: true})
	require.NoError(t, err)
	require.True(t, hasStage(tmpl, "crawl"), "dast adds a crawl stage")

	var vuln *pipeline.StageTemplate
	for i := range tmpl.Stages {
		if tmpl.Stages[i].Capability == pipeline.CapVulnScan {
			vuln = &tmpl.Stages[i]
		}
	}
	require.NotNil(t, vuln)

	convs := map[string]bool{}
	for _, in := range vuln.Inputs {
		convs[in.Convert] = true
	}
	require.True(t, convs["crawl_records_to_vuln_targets"], "parameterized URLs feed the vuln stage")
	require.True(t, convs["probe_records_to_vuln_targets"], "probe roots still feed the vuln stage")
}

func hasStage(tmpl pipeline.Template, name string) bool {
	for _, st := range tmpl.Stages {
		if st.Name == name {
			return true
		}
	}
	return false
}
