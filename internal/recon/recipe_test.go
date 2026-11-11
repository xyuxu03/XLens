package recon

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/scanner/pipeline"
)

func TestFixedRecipesAreLinearAndBounded(t *testing.T) {
	lengths := map[string]int{
		StrategyFull: 15, StrategyWeb: 9, StrategyNetwork: 8,
		StrategySubdomain: 5, StrategyTLS: 3,
	}
	for strategy, wantStages := range lengths {
		t.Run(strategy, func(t *testing.T) {
			tmpl, err := Template(strategy, false)
			require.NoError(t, err)
			require.Len(t, tmpl.Stages, wantStages)
			positions := map[string]int{}
			for i, st := range tmpl.Stages {
				positions[st.Name] = i
				require.Nil(t, st.Feedback, "fixed recipes never re-open phases")
				for _, in := range st.Inputs {
					require.False(t, in.Feedback)
					if in.From != pipeline.TargetSetSource {
						require.Less(t, positions[in.From], i, "input must come from an earlier phase")
					}
				}
			}
			require.Contains(t, positions, "san_resolve", "SAN expansion has exactly one entry phase")
		})
	}
}

func TestNoBruteKeepsRootAndRemovesProducer(t *testing.T) {
	tmpl, err := Template(StrategyFull, true)
	require.NoError(t, err)
	var resolve *pipeline.StageTemplate
	for i := range tmpl.Stages {
		st := &tmpl.Stages[i]
		require.NotEqual(t, "brute", st.Name)
		for _, in := range st.Inputs {
			require.NotEqual(t, "brute", in.From)
		}
		if st.Name == "resolve" {
			resolve = st
		}
	}
	require.NotNil(t, resolve)
	require.Contains(t, resolve.Inputs, pipeline.InputEdge{From: pipeline.TargetSetSource, Convert: "targets_to_resolve_names"})
}

func TestUnknownRecipeFails(t *testing.T) {
	_, err := Template("vuln", false)
	require.Error(t, err)
}

// TestFullRecipeIncludesVuln pins "full = 信息收集 + 漏洞扫描". The full
// strategy used to stop at collection, which meant nuclei never ran even
// though scan.go fed it tags; the vuln stage must stay wired to live web
// evidence (http/san_http/crawl) and optional so empty scopes skip it.
func TestFullRecipeIncludesVuln(t *testing.T) {
	tmpl, err := Template(StrategyFull, false)
	require.NoError(t, err)
	var vuln *pipeline.StageTemplate
	for i := range tmpl.Stages {
		if tmpl.Stages[i].Name == "vuln" {
			vuln = &tmpl.Stages[i]
		}
	}
	require.NotNil(t, vuln, "full must include a vuln stage")
	require.Equal(t, pipeline.CapVulnScan, vuln.Capability)
	require.True(t, vuln.Optional, "vuln is optional when there is no live web evidence")
	var from []string
	for _, in := range vuln.Inputs {
		from = append(from, in.Convert)
	}
	require.Contains(t, from, "probe_records_to_vuln_targets")
	require.Contains(t, from, "crawl_records_to_vuln_targets")
}
