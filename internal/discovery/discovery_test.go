package discovery

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/scanner/pipeline"
	"github.com/xyuxu/xlens/internal/rulesdata"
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

// TestParamsOverrideFeedback: legacy vuln feedback params remain compatible
// while core asset-recon strategies use fixed recipes.
func TestParamsOverrideFeedback(t *testing.T) {
	tmpl, err := Template("vuln", Params{MaxRounds: 2, MaxJobsPerStage: 42})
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
		if st.Name == "http" {
			http = &tmpl.Stages[i]
		}
	}
	require.NotNil(t, http, "web strategy must contain the http probe stage")
	require.Len(t, http.Inputs, 2)
	require.Equal(t, pipeline.TargetSetSource, http.Inputs[0].From)
	require.Equal(t, "targets_to_probe_urls", http.Inputs[0].Convert)
	require.Equal(t, "resolve", http.Inputs[1].From)
	require.Equal(t, "resolve_records_to_probe_targets", http.Inputs[1].Convert)
	require.False(t, http.Inputs[1].Feedback)
}

// TestChainStagesAreFixed: core web phases consume settled upstream output
// once, in order, instead of being re-opened by arbitrary feedback edges.
func TestChainStagesAreFixed(t *testing.T) {
	tmpl, err := Template("web", Params{})
	require.NoError(t, err)
	for _, st := range tmpl.Stages {
		require.Nil(t, st.Feedback, "stage %s", st.Name)
		for _, e := range st.Inputs {
			require.False(t, e.Feedback, "stage %s input %s", st.Name, e.From)
		}
	}
}

// TestSanExpansionIsBounded: certificate SANs feed one explicit resolve phase
// in each relevant recipe, never an unbounded feedback cycle.
func TestSanExpansionIsBounded(t *testing.T) {
	for _, name := range []string{"subdomain", "web", "full", "tls"} {
		tmpl, err := Template(name, Params{})
		require.NoError(t, err)
		found := 0
		for _, st := range tmpl.Stages {
			if st.Name != "san_resolve" {
				continue
			}
			found++
			require.Nil(t, st.Feedback)
			require.Equal(t, []pipeline.InputEdge{{From: "tls", Convert: "tls_records_to_resolve_names"}}, st.Inputs)
		}
		require.Equal(t, 1, found, "strategy %s must expand SANs exactly once", name)
	}
}

func TestFixedRecipeRejectsLegacyFeedbackParams(t *testing.T) {
	_, err := Template("web", Params{MaxRounds: 2})
	require.ErrorContains(t, err, "fixed recipe")
	_, err = Template("full", Params{MaxJobsPerStage: 100})
	require.ErrorContains(t, err, "fixed recipe")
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

// TestFullStrategyIncludesVuln: the full strategy runs curated nuclei tags
// after the recon chain (the vuln strategy remains the explicit narrow path).
func TestFullStrategyIncludesVuln(t *testing.T) {
	tmpl, err := Template("full", Params{})
	require.NoError(t, err)
	found := false
	for _, st := range tmpl.Stages {
		if st.Capability == pipeline.CapVulnScan {
			found = true
		}
	}
	require.True(t, found, "full strategy must include vuln_scan")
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

// TestLoadBruteWords: the default wordlist loads without a path and
// a custom file replaces it. The seed dictionary must be large enough for
// real-world subdomain bruteforcing (ARL-class ~19k entries).
func TestLoadBruteWords(t *testing.T) {
	// Install a rule-data loader pointing at the repo's brute-words.txt so
	// the runtime rule-loading path works in tests without a full data dir.
	dataDir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dataDir, "rules", "dicts"), 0o755))
	wordsSrc, err := os.ReadFile("../rules-data/dicts/brute-words.txt")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dataDir, "rules", "dicts", "brute-words.txt"), wordsSrc, 0o644))
	SetRuleLoader(rulesdata.New(dataDir, nil))

	embedded, err := LoadBruteWords("")
	require.NoError(t, err)
	require.NotEmpty(t, embedded)
	require.Contains(t, embedded, "api")
	require.Greater(t, len(embedded), 10000, "seed wordlist must be >10k for adequate coverage")

	path := t.TempDir() + "/words.txt"
	require.NoError(t, os.WriteFile(path, []byte("# comment\n\ncustom1\nCustom2  \n"), 0o600))
	words, err := LoadBruteWords(path)
	require.NoError(t, err)
	require.Equal(t, []string{"custom1", "custom2"}, words)
}

// TestNetworkFullStrategiesFingerprint: the network and full recipes carry a
// service fingerprint phase consuming settled port records in fixed order.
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
			require.Len(t, fp.Inputs, 1)
			require.Equal(t, "port", fp.Inputs[0].From)
			require.Empty(t, fp.Inputs[0].Convert, "port_records kind is consumed as-is")
			require.False(t, fp.Inputs[0].Feedback)
			require.Nil(t, fp.Feedback, "fixed recipes do not use feedback policies")
		})
	}
}
