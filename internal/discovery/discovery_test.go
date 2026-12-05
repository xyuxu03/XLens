package discovery

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/scanner/pipeline"
)

// TestAllStrategiesValidate: every strategy template must pass the pipeline
// contract validation (capabilities, converters, edge kinds).
// The type system is the rule engine's safety net (ADR 0009).
func TestAllStrategiesValidate(t *testing.T) {
	for _, name := range StrategyNames() {
		t.Run(name, func(t *testing.T) {
			_, err := Template(name, Params{})
			require.NoError(t, err, "strategy %s must validate with default params", name)
		})
	}
}

// TestWebStrategyNoPortScan: the web strategy probes common web ports
// directly — the port-scan capability must not appear in its stages. The http
// stage consumes THREE probe sources: the raw target set (explicit URL
// targets keep their query), resolved names (port/SNI-correct probing), and
// the public-archive lookups whose records join as extra probe targets —
// while crawl/api/sensitive and every later phase must NOT see archive output
// (archive records only enter the probe funnel here).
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

	// three probe sources with their exact converters
	require.Len(t, http.Inputs, 3)
	from := map[string]string{}
	for _, in := range http.Inputs {
		from[in.From] = in.Convert
	}
	require.Equal(t, map[string]string{
		pipeline.TargetSetSource: "targets_to_probe_urls",
		"resolve":                "resolve_records_to_probe_targets",
		"archive":                "archive_records_to_probe_targets",
	}, from, "http ingests original targets + resolved names + archive output")

	// archive feeds HTTP ONLY: crawl/api/sensitive/takeover… never see raw
	// archive URLs, so archive noise cannot pollute endpoint extraction or
	// secret mining.
	var archive *pipeline.StageTemplate
	for i, st := range tmpl.Stages {
		if st.Name == "archive" {
			require.Equal(t, pipeline.CapURLHistory, st.Capability, "archive is the url_history capability")
			require.True(t, st.Optional, "archive is a best-effort enrichment stage")
			require.Equal(t, "continue", st.OnFailure, "archive failure must not cancel http")
			archive = &tmpl.Stages[i]
		}
	}
	require.NotNil(t, archive, "web strategy must contain the archive stage")
	for _, st := range tmpl.Stages {
		if st.Name == "http" || st.Name == "archive" {
			continue
		}
		for _, in := range st.Inputs {
			require.NotEqual(t, "archive", in.From,
				"stage %s must not consume archive output (http-only fan-out)", st.Name)
		}
	}
}

// TestChainStagesAreFixed: core web phases consume settled upstream output
// once, in order, instead of being re-opened by arbitrary feedback edges.
func TestChainStagesAreFixed(t *testing.T) {
	tmpl, err := Template("web", Params{})
	require.NoError(t, err)
	for _, st := range tmpl.Stages {
		require.NotEmpty(t, st.Inputs, "stage %s", st.Name)
	}
}

// TestSanExpansionIsBounded: certificate SANs feed one explicit resolve phase
// in each relevant recipe, never an unbounded feedback cycle.
func TestSanExpansionIsBounded(t *testing.T) {
	for _, name := range []string{"subdomain", "web", "full", "tls", "vuln"} {
		tmpl, err := Template(name, Params{})
		require.NoError(t, err)
		found := 0
		for _, st := range tmpl.Stages {
			if st.Name != "san_resolve" {
				continue
			}
			found++
			require.Equal(t, []pipeline.InputEdge{{From: "tls", Convert: "tls_records_to_resolve_names"}}, st.Inputs)
		}
		require.Equal(t, 1, found, "strategy %s must expand SANs exactly once", name)
	}
}

func TestUnknownStrategy(t *testing.T) {
	_, err := Template("nope", Params{})
	require.ErrorContains(t, err, "unknown discovery strategy")
}

// TestVulnStrategyShape: the vuln strategy chains subdomain→resolve→http→tls
// (explicit SAN pass)→vuln, without port scanning; the curated tag presets
// exist.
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
		})
	}
}
