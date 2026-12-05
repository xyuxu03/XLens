package recon

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/scanner/pipeline"
)

func TestFixedRecipesAreLinearAndBounded(t *testing.T) {
	lengths := map[string]int{
		StrategyFull: 21, StrategyWeb: 14, StrategyNetwork: 8,
		StrategySubdomain: 6, StrategyTLS: 4, StrategyVuln: 10,
	}
	for strategy, wantStages := range lengths {
		t.Run(strategy, func(t *testing.T) {
			tmpl, err := Template(strategy, false)
			require.NoError(t, err)
			require.Len(t, tmpl.Stages, wantStages)
			positions := map[string]int{}
			for i, st := range tmpl.Stages {
				positions[st.Name] = i
				for _, in := range st.Inputs {
					if in.From != pipeline.TargetSetSource {
						require.Less(t, positions[in.From], i, "input must come from an earlier phase")
					}
				}
			}
			require.Contains(t, positions, "san_resolve", "SAN expansion has exactly one entry phase")
		})
	}
}

func TestFullRecipeRuntimeFeedsAPIWithoutBlockingFallback(t *testing.T) {
	tmpl, err := Template(StrategyFull, false)
	require.NoError(t, err)
	positions := map[string]int{}
	var runtimeStage, apiStage pipeline.StageTemplate
	for i, stage := range tmpl.Stages {
		positions[stage.Name] = i
		if stage.Name == "runtime" {
			runtimeStage = stage
		}
		if stage.Name == "api" {
			apiStage = stage
		}
	}
	require.Less(t, positions["crawl"], positions["runtime"])
	require.Less(t, positions["runtime"], positions["api"])
	require.Equal(t, pipeline.CapRuntimeCrawl, runtimeStage.Capability)
	require.True(t, runtimeStage.Optional)
	require.Equal(t, pipeline.OnFailureContinue, runtimeStage.OnFailure)
	require.Contains(t, apiStage.Inputs, pipeline.InputEdge{From: "runtime"})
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
	_, err := Template("custom", false)
	require.Error(t, err)
	_, err = Template("my-recon", false)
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

// TestVulnRecipeShape pins the fixed vulnerability recipe: the web chain
// (no port scan), one explicit SAN pass, and a nuclei stage fed by every probed
// web root. It replaces the legacy feedback graph but keeps its inputs —
// the raw target probe edge plus resolved names — so live-host coverage does
// not regress.
func TestVulnRecipeShape(t *testing.T) {
	tmpl, err := Template(StrategyVuln, false)
	require.NoError(t, err)
	positions := map[string]int{}
	for i, st := range tmpl.Stages {
		positions[st.Name] = i
		require.NotEqual(t, pipeline.CapPortScan, st.Capability, "vuln probes web ports directly, never port-scans")
	}
	require.Less(t, positions["subdomain"], positions["resolve"])
	require.Less(t, positions["resolve"], positions["http"])
	require.Less(t, positions["http"], positions["tls"])
	require.Less(t, positions["tls"], positions["san_resolve"])
	require.Less(t, positions["san_resolve"], positions["san_http"])
	require.Less(t, positions["san_http"], positions["vuln"])

	var http, vuln *pipeline.StageTemplate
	for i := range tmpl.Stages {
		switch tmpl.Stages[i].Name {
		case "http":
			http = &tmpl.Stages[i]
		case "vuln":
			vuln = &tmpl.Stages[i]
		}
	}
	require.NotNil(t, http)
	// The raw target-set probe edge is preserved from the legacy graph so URL
	// roots without resolvable names are still probed and scanned.
	require.Contains(t, http.Inputs, pipeline.InputEdge{From: pipeline.TargetSetSource, Convert: "targets_to_probe_targets"})
	require.Contains(t, http.Inputs, pipeline.InputEdge{From: "resolve", Convert: "resolve_records_to_probe_targets"})

	require.False(t, tmpl.Stages[len(tmpl.Stages)-1].Optional, "the vuln stage itself is required")
	var feeds []string
	for _, in := range vuln.Inputs {
		feeds = append(feeds, in.From+":"+in.Convert)
	}
	require.Contains(t, feeds, "http:probe_records_to_vuln_targets")
	require.Contains(t, feeds, "san_http:probe_records_to_vuln_targets")
	require.NotContains(t, feeds, "crawl:crawl_records_to_vuln_targets", "crawl is dast-only")
}

// TestVulnRecipeDastAddsCrawl: dast inserts the optional crawl phase between
// the probes and nuclei, feeding parameterized URLs into the vuln stage.
func TestVulnRecipeDastAddsCrawl(t *testing.T) {
	tmpl, err := VulnTemplate(false, true)
	require.NoError(t, err)
	positions := map[string]int{}
	for i, st := range tmpl.Stages {
		positions[st.Name] = i
	}
	crawl, ok := positions["crawl"]
	require.True(t, ok, "dast must add the crawl phase")
	require.True(t, tmpl.Stages[crawl].Optional)
	require.Less(t, positions["san_http"], crawl)
	require.Less(t, crawl, positions["vuln"])

	var vuln *pipeline.StageTemplate
	vulnIdx := positions["vuln"]
	vuln = &tmpl.Stages[vulnIdx]
	var fromCrawl bool
	for _, in := range vuln.Inputs {
		if in.From == "crawl" && in.Convert == "crawl_records_to_vuln_targets" {
			fromCrawl = true
		}
	}
	require.True(t, fromCrawl, "crawl records must feed the vuln stage under dast")

	crawls := tmpl.Stages[crawl]
	var fromSite bool
	for _, in := range crawls.Inputs {
		if in.From == "http" || in.From == "san_http" {
			fromSite = true
		}
	}
	require.True(t, fromSite, "crawl roots come from probed web assets")
}

// TestVulnRecipeNoBrute drops the bruteforce stage like every other recipe.
func TestVulnRecipeNoBrute(t *testing.T) {
	tmpl, err := VulnTemplate(true, false)
	require.NoError(t, err)
	for _, st := range tmpl.Stages {
		require.NotEqual(t, "brute", st.Name)
		for _, in := range st.Inputs {
			require.NotEqual(t, "brute", in.From)
		}
	}
}

// TestTakeoverCoversBothResolvePasses pins the takeover stage shape: it is
// optional, terminal, and consumes BOTH resolve passes (initial + explicit
// san_resolve) through the identity edge — dangling CNAME records (no IPs)
// must reach it. It must be present in every domain-flavored strategy and
// absent from network.
func TestTakeoverCoversBothResolvePasses(t *testing.T) {
	for _, strategy := range []string{StrategyFull, StrategyWeb, StrategyVuln, StrategySubdomain, StrategyTLS} {
		t.Run(strategy, func(t *testing.T) {
			tmpl, err := Template(strategy, false)
			require.NoError(t, err)
			var takeover *pipeline.StageTemplate
			for i := range tmpl.Stages {
				if tmpl.Stages[i].Name == "takeover" {
					takeover = &tmpl.Stages[i]
				}
			}
			require.NotNil(t, takeover, "domain strategies carry the takeover stage")
			require.Equal(t, pipeline.CapTakeover, takeover.Capability)
			require.True(t, takeover.Optional)
			require.ElementsMatch(t, []pipeline.InputEdge{{From: "resolve"}, {From: "san_resolve"}}, takeover.Inputs)
		})
	}
	tmpl, err := Template(StrategyNetwork, false)
	require.NoError(t, err)
	for _, st := range tmpl.Stages {
		require.NotEqual(t, "takeover", st.Name, "network strategy must not carry takeover")
	}
}

// TestArchiveStageShape pins the url_history stage: optional, continue-on-
// failure, target-set input only, and its records reach http_probe through
// the explicit archive converter. http must come AFTER archive.
func TestArchiveStageShape(t *testing.T) {
	for _, strategy := range []string{StrategyFull, StrategyWeb, StrategyVuln} {
		t.Run(strategy, func(t *testing.T) {
			tmpl, err := Template(strategy, false)
			require.NoError(t, err)
			archiveIdx, httpIdx := -1, -1
			for i := range tmpl.Stages {
				switch tmpl.Stages[i].Name {
				case "archive":
					archiveIdx = i
				case "http":
					httpIdx = i
				}
			}
			require.Greater(t, archiveIdx, -1, "web strategies carry the archive stage")
			require.Greater(t, httpIdx, archiveIdx, "archive records must exist before http consumes them")
			archive := &tmpl.Stages[archiveIdx]
			require.Equal(t, pipeline.CapURLHistory, archive.Capability)
			require.True(t, archive.Optional)
			require.Equal(t, pipeline.OnFailureContinue, archive.OnFailure)
			require.Equal(t, []pipeline.InputEdge{{From: pipeline.TargetSetSource}}, archive.Inputs,
				"archive queries original target-set domains only")

			http := &tmpl.Stages[httpIdx]
			var archiveEdge bool
			for _, in := range http.Inputs {
				if in.From == "archive" && in.Convert == "archive_records_to_probe_targets" {
					archiveEdge = true
				}
			}
			require.True(t, archiveEdge, "archived URLs enter http_probe through the archive converter")
		})
	}
	tmpl, err := Template(StrategyNetwork, false)
	require.NoError(t, err)
	for _, st := range tmpl.Stages {
		require.NotEqual(t, "archive", st.Name, "network strategy must not carry archive")
	}
}

// TestArchiveCompileRoundTrip compiles the full recipe through the spec
// pipeline to prove the new stages pass ValidateTemplate + option/schema
// checks end to end.
func TestArchiveCompileRoundTrip(t *testing.T) {
	for _, strategy := range []string{StrategyFull, StrategyWeb, StrategySubdomain, StrategyTLS, StrategyVuln, StrategyNetwork} {
		t.Run(strategy, func(t *testing.T) {
			tmpl, err := Template(strategy, false)
			require.NoError(t, err)
			require.NoError(t, pipeline.ValidateTemplate(tmpl))
		})
	}
}

// TestSensitiveStageShape pins the sensitive_scan stage: optional +
// continue-on-failure, after crawl/api, fed by BOTH probe passes and the
// crawl records through the dedicated converters, and the api stage must
// carry {"secrets": false} so the legacy secret sink never duplicates the
// engine's findings. subdomain/network/tls must not carry it.
func TestSensitiveStageShape(t *testing.T) {
	// Template(strategy, true) drops brute AND runs the vuln strategy
	// without dast, so the api/sensitive pair is checked on web/full here
	// and on the dast variant of the vuln recipe below.
	for _, strategy := range []string{StrategyFull, StrategyWeb} {
		t.Run(strategy, func(t *testing.T) {
			tmpl, err := Template(strategy, true)
			require.NoError(t, err)
			var sensitive, api *pipeline.StageTemplate
			sensitiveIdx, apiIdx, crawlIdx := -1, -1, -1
			for i := range tmpl.Stages {
				switch tmpl.Stages[i].Name {
				case "sensitive":
					sensitive = &tmpl.Stages[i]
					sensitiveIdx = i
				case "api":
					api = &tmpl.Stages[i]
					apiIdx = i
				case "crawl":
					crawlIdx = i
				}
			}
			require.NotNil(t, sensitive, "web strategies carry the sensitive stage")
			require.Equal(t, pipeline.CapSensitiveScan, sensitive.Capability)
			require.True(t, sensitive.Optional)
			require.Equal(t, pipeline.OnFailureContinue, sensitive.OnFailure)
			require.Greater(t, sensitiveIdx, apiIdx, "sensitive runs after crawl/api")
			require.Equal(t, []pipeline.InputEdge{
				{From: "http", Convert: "probe_records_to_sensitive_targets"},
				{From: "san_http", Convert: "probe_records_to_sensitive_targets"},
				{From: "crawl", Convert: "crawl_records_to_sensitive_targets"},
			}, sensitive.Inputs, "only live probe/crawl records reach the engine")

			if api != nil {
				require.Equal(t, map[string]any{"secrets": false}, api.Options,
					"the legacy api_extract secret sink is disabled in fixed recipes")
			} else {
				require.Less(t, crawlIdx, 0, "no dast: no crawl/api stage expected")
			}
		})
	}
	for _, strategy := range []string{StrategySubdomain, StrategyNetwork, StrategyTLS} {
		t.Run(strategy, func(t *testing.T) {
			tmpl, err := Template(strategy, false)
			require.NoError(t, err)
			for _, st := range tmpl.Stages {
				require.NotEqual(t, "sensitive", st.Name, "%s must not carry sensitive_scan", strategy)
			}
		})
	}
}

// TestSensitiveStageShapeVulnDast covers the dast variant of the vuln
// recipe: crawl/api/sensitive all present, api without the legacy sink.
func TestSensitiveStageShapeVulnDast(t *testing.T) {
	tmpl, err := VulnTemplate(false, true)
	require.NoError(t, err)
	var sensitive, api *pipeline.StageTemplate
	for i := range tmpl.Stages {
		switch tmpl.Stages[i].Name {
		case "sensitive":
			sensitive = &tmpl.Stages[i]
		case "api":
			api = &tmpl.Stages[i]
		}
	}
	require.NotNil(t, sensitive, "dast vuln carries the sensitive stage")
	require.Equal(t, pipeline.CapSensitiveScan, sensitive.Capability)
	require.True(t, sensitive.Optional)
	require.Equal(t, pipeline.OnFailureContinue, sensitive.OnFailure)
	require.NotNil(t, api)
	require.Equal(t, map[string]any{"secrets": false}, api.Options)
}

// TestAPIFeedbackChainShape pins the deterministic api_extract feedback
// chain: after api (and only there) the recipes add ONE bounded resolve pass
// over JS-mined domains and ONE http-probe pass that checks endpoint-candidate
// liveness. The chain must stay linear (api → api_resolve → api_http), use
// the registered converters, stay optional (an enrichment pass must never
// cancel the scan core), and must NOT rewire sensitive/vuln/fuzz — their
// inputs keep the original semantics. A recipe without the api stage
// (subdomain/network/tls, vuln without dast) must not carry the chain.
func TestAPIFeedbackChainShape(t *testing.T) {
	for _, tc := range []struct {
		name  string
		build func() (pipeline.Template, error)
	}{
		{"full", func() (pipeline.Template, error) { return Template(StrategyFull, false) }},
		{"web", func() (pipeline.Template, error) { return Template(StrategyWeb, false) }},
		{"full-nobrute", func() (pipeline.Template, error) { return Template(StrategyFull, true) }},
		{"vuln-dast", func() (pipeline.Template, error) { return VulnTemplate(false, true) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tmpl, err := tc.build()
			require.NoError(t, err)
			require.NoError(t, pipeline.ValidateTemplate(tmpl))

			positions := map[string]int{}
			stages := map[string]*pipeline.StageTemplate{}
			for i := range tmpl.Stages {
				st := &tmpl.Stages[i]
				positions[st.Name] = i
				stages[st.Name] = st
			}
			apiResolve, hasResolve := stages["api_resolve"]
			apiHTTP, hasHTTP := stages["api_http"]
			if _, hasAPI := stages["api"]; !hasAPI {
				require.False(t, hasResolve, "no api stage → no api feedback chain")
				require.False(t, hasHTTP, "no api stage → no api feedback chain")
				return
			}
			require.True(t, hasResolve && hasHTTP, "recipes with an api stage carry the feedback chain")
			require.Less(t, positions["api"], positions["api_resolve"], "api_resolve runs once, after api")
			require.Less(t, positions["api_resolve"], positions["api_http"], "api_http consumes the resolved domains")

			require.Equal(t, pipeline.CapResolve, apiResolve.Capability)
			require.True(t, apiResolve.Optional)
			require.Equal(t, []pipeline.InputEdge{
				{From: "api", Convert: "domain_records_to_resolve_names"},
			}, apiResolve.Inputs, "JS-mined domains resolve through the existing converter")

			require.Equal(t, pipeline.CapHTTPProbe, apiHTTP.Capability)
			require.True(t, apiHTTP.Optional)
			require.ElementsMatch(t, []pipeline.InputEdge{
				{From: "api", Convert: "api_records_to_probe_targets"},
				{From: "api_resolve", Convert: "resolve_records_to_probe_targets"},
			}, apiHTTP.Inputs, "endpoint candidates probe for liveness next to the resolved JS domains")

			// Downstream stages keep their original semantics: nothing may
			// consume the new chain but the asset graph via ordinary probe
			// reduction.
			for _, name := range []string{"sensitive", "vuln", "fuzz"} {
				st, ok := stages[name]
				if !ok {
					continue
				}
				for _, in := range st.Inputs {
					require.NotEqual(t, "api_resolve", in.From, "%s must not consume the api chain", name)
					require.NotEqual(t, "api_http", in.From, "%s must not consume the api chain", name)
				}
			}
		})
	}
	for _, strategy := range []string{StrategyNetwork, StrategySubdomain, StrategyTLS} {
		t.Run("no-chain-"+strategy, func(t *testing.T) {
			tmpl, err := Template(strategy, false)
			require.NoError(t, err)
			for _, st := range tmpl.Stages {
				require.NotEqual(t, "api", st.Name)
				require.NotEqual(t, "api_resolve", st.Name)
				require.NotEqual(t, "api_http", st.Name)
			}
		})
	}
	// vuln WITHOUT dast keeps the pre-chain shape: no crawl/api at all.
	noDast, err := VulnTemplate(false, false)
	require.NoError(t, err)
	for _, st := range noDast.Stages {
		require.NotEqual(t, "api_resolve", st.Name)
		require.NotEqual(t, "api_http", st.Name)
	}
}
