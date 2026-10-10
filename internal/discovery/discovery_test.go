package discovery

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/scanner/pipeline"
)

// TestAllStrategiesValidate: every strategy template must pass the pipeline
// contract validation (capabilities, converters, edge kinds, feedback pairing)
// — the type system is the rule engine's safety net (ADR 0009).
func TestAllStrategiesValidate(t *testing.T) {
	for _, name := range StrategyNames() {
		t.Run(name, func(t *testing.T) {
			_, err := Template(name, Params{})
			require.NoError(t, err, "strategy %s must validate with default params", name)
		})
	}
}

// TestParamsOverrideFeedback: user params (max_rounds / max_jobs_per_stage)
// must land in every feedback policy of the materialized template.
func TestParamsOverrideFeedback(t *testing.T) {
	tmpl, err := Template("web", Params{MaxRounds: 2, MaxJobsPerStage: 42})
	require.NoError(t, err)
	for _, st := range tmpl.Stages {
		if st.Feedback == nil {
			continue
		}
		require.True(t, st.Feedback.Enabled)
		require.Equal(t, 2, st.Feedback.MaxRounds)
		require.Equal(t, 42, st.Feedback.Budget, "stage %s", st.Name)
	}
}

// TestWebStrategyNoPortScan: the web strategy probes common web ports
// directly — the port-scan capability must not appear in its stages.
func TestWebStrategyNoPortScan(t *testing.T) {
	tmpl, err := Template("web", Params{})
	require.NoError(t, err)
	for _, st := range tmpl.Stages {
		require.NotEqual(t, pipeline.CapPortScan, st.Capability,
			"web strategy must not port-scan (ADR 0009)")
	}
	var http *pipeline.StageTemplate
	for i, st := range tmpl.Stages {
		if st.Capability == pipeline.CapHTTPProbe {
			http = &tmpl.Stages[i]
		}
	}
	require.NotNil(t, http, "web strategy must contain the http probe stage")
	// The direct-probe edge: resolve records → probe targets, marked feedback
	// so the stage re-opens whenever new hosts resolve.
	require.Len(t, http.Inputs, 1)
	require.Equal(t, "resolve", http.Inputs[0].From)
	require.Equal(t, "resolve_records_to_probe_targets", http.Inputs[0].Convert)
	require.True(t, http.Inputs[0].Feedback)
}

// TestChainStagesFeedbackDriven: every chain stage (http/tls/crawl/api in the
// web strategy) carries a feedback edge — expansion is event-driven through
// the scheduler's checkFeedback, not a fixed one-shot DAG.
func TestChainStagesFeedbackDriven(t *testing.T) {
	tmpl, err := Template("web", Params{})
	require.NoError(t, err)
	hasFB := func(cap string) bool {
		for _, st := range tmpl.Stages {
			if st.Capability != cap {
				continue
			}
			for _, e := range st.Inputs {
				if e.Feedback {
					return true
				}
			}
		}
		return false
	}
	for _, cap := range []string{pipeline.CapHTTPProbe, pipeline.CapTLSInspect, pipeline.CapCrawl, pipeline.CapAPIExtract} {
		require.True(t, hasFB(cap), "%s stage must be feedback-driven", cap)
	}
}

// TestSanFeedbackPresent: the certificate-SAN → resolve loop (the classic
// event-driven expansion) exists in subdomain/web/full/tls strategies.
func TestSanFeedbackPresent(t *testing.T) {
	for _, name := range []string{"subdomain", "web", "full", "tls"} {
		tmpl, err := Template(name, Params{})
		require.NoError(t, err)
		found := false
		for _, st := range tmpl.Stages {
			if st.Capability != pipeline.CapResolve {
				continue
			}
			for _, e := range st.Inputs {
				if e.Feedback && e.From == "tls" && e.Convert == "tls_records_to_resolve_names" {
					found = true
				}
			}
		}
		require.True(t, found, "strategy %s must close the SAN→resolve feedback loop", name)
	}
}

func TestUnknownStrategy(t *testing.T) {
	_, err := Template("nope", Params{})
	require.ErrorContains(t, err, "unknown discovery strategy")
}

// TestVulnStrategyShape: the vuln strategy chains subdomain→resolve→http→tls
// (SAN feedback)→vuln, without port scanning; the curated tag presets exist.
func TestVulnStrategyShape(t *testing.T) {
	tmpl, err := Template("vuln", Params{})
	require.NoError(t, err)
	caps := map[string]bool{}
	for _, st := range tmpl.Stages {
		caps[st.Capability] = true
	}
	require.False(t, caps[pipeline.CapPortScan], "vuln strategy probes web ports directly")
	require.True(t, caps[pipeline.CapVulnScan], "vuln stage present")
	require.NotEmpty(t, DefaultVulnTags, "curated tag presets required")
	require.Contains(t, DefaultVulnTags, "cve", "cve tag must be included for CVE coverage")
	require.NotEmpty(t, DefaultVulnSeverities, "default severities required")
}

// TestFullStrategyHasVulnStage: the full strategy must include a vuln_scan
// stage so a one-click full discovery also runs nuclei (P0 fix — previously
// full had 11 stages but no vuln, so the most comprehensive strategy scanned
// zero vulnerabilities).
func TestFullStrategyHasVulnStage(t *testing.T) {
	tmpl, err := Template("full", Params{})
	require.NoError(t, err)
	var vuln *pipeline.StageTemplate
	for i, st := range tmpl.Stages {
		if st.Capability == pipeline.CapVulnScan {
			vuln = &tmpl.Stages[i]
		}
	}
	require.NotNil(t, vuln, "full strategy must include a vuln_scan stage")
	// The vuln stage must consume probed web assets (live URLs), not raw targets.
	var fromHTTP bool
	for _, e := range vuln.Inputs {
		if e.From == "http" {
			fromHTTP = true
		}
	}
	require.True(t, fromHTTP, "full strategy vuln stage must consume http probe records")
}

// TestParamsTagsOverride: user tag selection lands in the params (the service
// layer injects them into the scan's capability options).
func TestParamsTagsOverride(t *testing.T) {
	_, err := Template("vuln", Params{Tags: []string{"cve", "rce"}})
	require.NoError(t, err)
}

// TestBruteStageOnByDefault: the subdomain/web/full/vuln strategies carry the
// active subdomain bruteforce stage (P2, ADR 0009) feeding resolve.
func TestBruteStageOnByDefault(t *testing.T) {
	for _, name := range []string{"subdomain", "web", "full", "vuln"} {
		tmpl, err := Template(name, Params{})
		require.NoError(t, err)
		var brute, resolve *pipeline.StageTemplate
		for i, st := range tmpl.Stages {
			switch st.Name {
			case "brute":
				brute = &tmpl.Stages[i]
			case "resolve":
				resolve = &tmpl.Stages[i]
			}
		}
		require.NotNil(t, brute, "%s must contain the brute stage", name)
		require.NotNil(t, resolve, "%s must contain the resolve stage", name)
		var fromBrute bool
		for _, e := range resolve.Inputs {
			if e.From == "brute" {
				fromBrute = true
			}
		}
		require.True(t, fromBrute, "%s resolve must consume brute outputs", name)
	}
}

// TestNoBruteDropsStage: params.no_brute removes the bruteforce stage and
// every edge consuming it.
func TestNoBruteDropsStage(t *testing.T) {
	tmpl, err := Template("web", Params{NoBrute: true})
	require.NoError(t, err)
	for _, st := range tmpl.Stages {
		require.NotEqual(t, "brute", st.Name, "no_brute must drop the brute stage")
		for _, e := range st.Inputs {
			require.NotEqual(t, "brute", e.From, "no_brute must drop brute edges")
		}
	}
}

// TestLoadBruteWords: the embedded default wordlist loads without a path and
// a custom file replaces it. The embedded dictionary must be large enough for
// real-world subdomain bruteforcing (ARL-class ~19k entries).
func TestLoadBruteWords(t *testing.T) {
	embedded, err := LoadBruteWords("")
	require.NoError(t, err)
	require.NotEmpty(t, embedded)
	require.Contains(t, embedded, "api")
	require.Greater(t, len(embedded), 10000, "embedded wordlist must be >10k for adequate coverage")

	path := t.TempDir() + "/words.txt"
	require.NoError(t, os.WriteFile(path, []byte("# comment\n\ncustom1\nCustom2  \n"), 0o600))
	words, err := LoadBruteWords(path)
	require.NoError(t, err)
	require.Equal(t, []string{"custom1", "custom2"}, words)
}

// TestNetworkFullStrategiesFingerprint: the network and full strategies carry
// the service fingerprint stage consuming port records via a feedback edge —
// new ports from later feedback rounds are fingerprinted too.
func TestNetworkFullStrategiesFingerprint(t *testing.T) {
	for _, name := range []string{"network", "full"} {
		t.Run(name, func(t *testing.T) {
			tmpl, err := Template(name, Params{})
			require.NoError(t, err)
			var fp *pipeline.StageTemplate
			var port *pipeline.StageTemplate
			for i, st := range tmpl.Stages {
				if st.Capability == pipeline.CapServiceFP {
					fp = &tmpl.Stages[i]
				}
				if st.Capability == pipeline.CapPortScan {
					port = &tmpl.Stages[i]
				}
			}
			require.NotNil(t, fp, "fingerprint stage present")
			require.NotNil(t, port, "port stage present")
			// Single feedback edge from the port stage, no converter: the
			// terminal capability consumes port records directly.
			require.Len(t, fp.Inputs, 1)
			require.Equal(t, "port", fp.Inputs[0].From)
			require.Empty(t, fp.Inputs[0].Convert, "port_records kind is consumed as-is")
			require.True(t, fp.Inputs[0].Feedback)
			require.True(t, fp.Feedback.Enabled, "feedback policy paired with the edge")
		})
	}
}
