// Package recon defines the product's fixed, bounded recon recipes. Recipes
// deliberately compile to the existing persisted stage/job machinery, but do
// not expose arbitrary DAGs or feedback cycles to users.
package recon

import (
	"fmt"

	"github.com/xyuxu/xlens/internal/scanner/pipeline"
)

const (
	StrategySubdomain = "subdomain"
	StrategyWeb       = "web"
	StrategyNetwork   = "network"
	StrategyFull      = "full"
	StrategyTLS       = "tls"
	// StrategyVuln is the fixed vulnerability recipe: the web discovery chain
	// plus a nuclei pass over every live web root. Tags/severities/DAST are
	// selected by the service layer (service/scan) via the policy override.
	StrategyVuln = "vuln"
)

func edge(from, convert string) pipeline.InputEdge {
	return pipeline.InputEdge{From: from, Convert: convert}
}

func target(convert string) pipeline.InputEdge {
	return edge(pipeline.TargetSetSource, convert)
}

func stage(name, capability string, inputs ...pipeline.InputEdge) pipeline.StageTemplate {
	return pipeline.StageTemplate{Name: name, Capability: capability, Inputs: inputs}
}

func optional(stage pipeline.StageTemplate) pipeline.StageTemplate {
	stage.Optional = true
	return stage
}

// continueOnFailure marks a stage whose failure must not cancel its
// dependents. Used for best-effort enrichment stages (public archives) that
// must never drag the main scan down when the upstream source is unavailable.
func continueOnFailure(stage pipeline.StageTemplate) pipeline.StageTemplate {
	stage.OnFailure = pipeline.OnFailureContinue
	return stage
}

// Template returns a linear recipe for a discovery strategy. SAN expansion is
// represented by explicit san_* stages and therefore executes at most once;
// no stage carries a feedback edge or feedback policy. Strategy fixed names
// only — user-defined pipelines are not part of this catalog.
func Template(strategy string, noBrute bool) (pipeline.Template, error) {
	if strategy == StrategyVuln {
		return VulnTemplate(noBrute, false)
	}
	var stages []pipeline.StageTemplate
	switch strategy {
	case StrategyFull:
		stages = []pipeline.StageTemplate{
			stage("subdomain", pipeline.CapSubdomain, target("")),
			stage("brute", pipeline.CapGenerate, target("targets_to_resolve_names"), edge("subdomain", "subdomain_records_to_resolve_names")),
			stage("resolve", pipeline.CapResolve, target("targets_to_resolve_names"), edge("subdomain", "subdomain_records_to_resolve_names"), edge("brute", "subdomain_records_to_resolve_names")),
			// archive (url_history) queries public archives for the ORIGINAL
			// target-set domains only; its records join http_probe as extra
			// probe targets and reach crawl/vuln only when probed alive.
			continueOnFailure(optional(stage("archive", pipeline.CapURLHistory, target("")))),
			stage("port", pipeline.CapPortScan, target("targets_to_port_targets"), edge("resolve", "resolve_records_to_port_targets")),
			stage("fingerprint", pipeline.CapServiceFP, edge("port", "")),
			stage("http", pipeline.CapHTTPProbe, target("targets_to_probe_urls"), edge("port", "port_records_to_probe_targets"), edge("archive", "archive_records_to_probe_targets")),
			stage("tls", pipeline.CapTLSInspect, edge("port", "port_records_to_tls_hosts")),
			stage("san_resolve", pipeline.CapResolve, edge("tls", "tls_records_to_resolve_names")),
			stage("san_port", pipeline.CapPortScan, edge("san_resolve", "resolve_records_to_port_targets")),
			stage("san_http", pipeline.CapHTTPProbe, edge("san_port", "port_records_to_probe_targets")),
			// takeover covers BOTH resolve passes (initial + explicit
			// san_resolve); confirmed results reduce to vulnerabilities and
			// duplicates collapse in the asset store.
			optional(stage("takeover", pipeline.CapTakeover, edge("resolve", ""), edge("san_resolve", ""))),
			optional(stage("crawl", pipeline.CapCrawl, edge("http", "probe_records_to_crawl_roots"), edge("san_http", "probe_records_to_crawl_roots"))),
			// The full/deep recipe adds one optional browser runtime pass with
			// zero model calls. Runtime observations feed the same api_extract
			// chain; a missing Chrome or a runtime failure never blocks the
			// deterministic static fallback.
			continueOnFailure(optional(stage("runtime", pipeline.CapRuntimeCrawl,
				edge("http", "probe_records_to_crawl_roots"),
				edge("san_http", "probe_records_to_crawl_roots")))),
			// api loses the legacy secret sink here: sensitive_scan owns
			// secret mining with the authenticated page fetch. Endpoint and
			// domain extraction stay. Atomic capability_run keeps the
			// default (no options snapshot → unchanged behavior).
			withStageOptions(stage("api", pipeline.CapAPIExtract,
				edge("crawl", ""),
				edge("runtime", ""),
				edge("http", "probe_records_to_crawl_records"),
				edge("san_http", "probe_records_to_crawl_records")), map[string]any{"secrets": false}),
			// The deterministic api feedback chain (one bounded pass, no
			// feedback edge ever returns to an earlier stage): JS-mined
			// domains resolve once (api_resolve) and are probed with the
			// web-strategy probe set, while endpoint candidates are checked
			// for liveness by api_http through the endpoint-only converter.
			// Optional: an enrichment pass must never cancel the scan core.
			optional(stage("api_resolve", pipeline.CapResolve, edge("api", "domain_records_to_resolve_names"))),
			optional(stage("api_http", pipeline.CapHTTPProbe,
				edge("api", "api_records_to_probe_targets"),
				edge("api_resolve", "resolve_records_to_probe_targets"))),
			// sensitive_scan mines secret candidates from LIVE pages only
			// (probe survivors + crawl records), with the project auth
			// material and the per-project rule snapshot. After crawl/api
			// so the freshest URL surface is in the inputs.
			continueOnFailure(optional(stage("sensitive", pipeline.CapSensitiveScan,
				edge("http", "probe_records_to_sensitive_targets"),
				edge("san_http", "probe_records_to_sensitive_targets"),
				edge("crawl", "crawl_records_to_sensitive_targets")))),
			// full is the "everything" strategy: it carries a bounded,
			// curated nuclei pass over live web assets (tags/severities come
			// from the vuln policy override in service/scan.go). Optional so
			// a scan with no live web targets simply skips it.
			optional(stage("vuln", pipeline.CapVulnScan,
				edge("http", "probe_records_to_vuln_targets"),
				edge("san_http", "probe_records_to_vuln_targets"),
				edge("crawl", "crawl_records_to_vuln_targets"))),
			optional(stage("fuzz", pipeline.CapFuzz, edge("http", "probe_records_to_fuzz_roots"), edge("san_http", "probe_records_to_fuzz_roots"))),
			optional(stage("asn", pipeline.CapASNResolve, edge("resolve", "resolve_records_to_asn_targets"))),
		}
	case StrategyWeb:
		stages = []pipeline.StageTemplate{
			stage("subdomain", pipeline.CapSubdomain, target("")),
			stage("brute", pipeline.CapGenerate, target("targets_to_resolve_names"), edge("subdomain", "subdomain_records_to_resolve_names")),
			stage("resolve", pipeline.CapResolve, target("targets_to_resolve_names"), edge("subdomain", "subdomain_records_to_resolve_names"), edge("brute", "subdomain_records_to_resolve_names")),
			continueOnFailure(optional(stage("archive", pipeline.CapURLHistory, target("")))),
			stage("http", pipeline.CapHTTPProbe, target("targets_to_probe_urls"), edge("resolve", "resolve_records_to_probe_targets"), edge("archive", "archive_records_to_probe_targets")),
			stage("tls", pipeline.CapTLSInspect, edge("http", "probe_records_to_tls_hosts")),
			stage("san_resolve", pipeline.CapResolve, edge("tls", "tls_records_to_resolve_names")),
			stage("san_http", pipeline.CapHTTPProbe, edge("san_resolve", "resolve_records_to_probe_targets")),
			optional(stage("takeover", pipeline.CapTakeover, edge("resolve", ""), edge("san_resolve", ""))),
			optional(stage("crawl", pipeline.CapCrawl, edge("http", "probe_records_to_crawl_roots"), edge("san_http", "probe_records_to_crawl_roots"))),
			// api loses the legacy secret sink here (see full): sensitive_scan
			// owns secret mining; endpoint/domain extraction stays. The same
			// bounded api feedback chain as full closes the loop after it.
			withStageOptions(stage("api", pipeline.CapAPIExtract,
				edge("crawl", ""),
				edge("http", "probe_records_to_crawl_records"),
				edge("san_http", "probe_records_to_crawl_records")), map[string]any{"secrets": false}),
			optional(stage("api_resolve", pipeline.CapResolve, edge("api", "domain_records_to_resolve_names"))),
			optional(stage("api_http", pipeline.CapHTTPProbe,
				edge("api", "api_records_to_probe_targets"),
				edge("api_resolve", "resolve_records_to_probe_targets"))),
			continueOnFailure(optional(stage("sensitive", pipeline.CapSensitiveScan,
				edge("http", "probe_records_to_sensitive_targets"),
				edge("san_http", "probe_records_to_sensitive_targets"),
				edge("crawl", "crawl_records_to_sensitive_targets")))),
		}
	case StrategyNetwork:
		stages = []pipeline.StageTemplate{
			stage("resolve", pipeline.CapResolve, target("targets_to_resolve_names")),
			stage("port", pipeline.CapPortScan, target("targets_to_port_targets"), edge("resolve", "resolve_records_to_port_targets")),
			stage("fingerprint", pipeline.CapServiceFP, edge("port", "")),
			stage("http", pipeline.CapHTTPProbe, target("targets_to_probe_urls"), edge("port", "port_records_to_probe_targets")),
			stage("tls", pipeline.CapTLSInspect, edge("port", "port_records_to_tls_hosts")),
			stage("san_resolve", pipeline.CapResolve, edge("tls", "tls_records_to_resolve_names")),
			stage("san_port", pipeline.CapPortScan, edge("san_resolve", "resolve_records_to_port_targets")),
			stage("san_http", pipeline.CapHTTPProbe, edge("san_port", "port_records_to_probe_targets")),
		}
	case StrategySubdomain:
		stages = []pipeline.StageTemplate{
			stage("subdomain", pipeline.CapSubdomain, target("")),
			stage("brute", pipeline.CapGenerate, target("targets_to_resolve_names"), edge("subdomain", "subdomain_records_to_resolve_names")),
			stage("resolve", pipeline.CapResolve, target("targets_to_resolve_names"), edge("subdomain", "subdomain_records_to_resolve_names"), edge("brute", "subdomain_records_to_resolve_names")),
			stage("tls", pipeline.CapTLSInspect, edge("resolve", "resolve_records_to_tls_hosts")),
			stage("san_resolve", pipeline.CapResolve, edge("tls", "tls_records_to_resolve_names")),
			optional(stage("takeover", pipeline.CapTakeover, edge("resolve", ""), edge("san_resolve", ""))),
		}
	case StrategyTLS:
		stages = []pipeline.StageTemplate{
			stage("resolve", pipeline.CapResolve, target("targets_to_resolve_names")),
			stage("tls", pipeline.CapTLSInspect, edge("resolve", "resolve_records_to_tls_hosts")),
			stage("san_resolve", pipeline.CapResolve, edge("tls", "tls_records_to_resolve_names")),
			optional(stage("takeover", pipeline.CapTakeover, edge("resolve", ""), edge("san_resolve", ""))),
		}
	default:
		return pipeline.Template{}, fmt.Errorf("no fixed recipe for strategy %q", strategy)
	}

	if noBrute {
		stages = withoutBrute(stages)
	}
	tmpl := pipeline.Template{Name: strategy, Stages: stages}
	if err := pipeline.ValidateTemplate(tmpl); err != nil {
		return pipeline.Template{}, fmt.Errorf("validate %s recipe: %w", strategy, err)
	}
	return tmpl, nil
}

// VulnTemplate returns the fixed vulnerability-scanning recipe: the web
// discovery chain (subdomain → resolve → http → tls) with a single explicit
// SAN expansion pass, then nuclei over every live web root. It mirrors the
// legacy feedback graph's coverage — the http phase probes both the raw
// target set (URL/domain roots on their default web ports) and everything
// DNS resolved — but expands certificate SANs exactly once via explicit
// san_* phases instead of re-opening earlier stages.
//
// Dast adds the crawl phase (optional) and feeds the parameterized URLs it
// discovers into the vuln stage as well, so nuclei's DAST/injection
// templates have parameters to test. Tags/severities ride the scan's
// capability-options snapshot via the service layer.
func VulnTemplate(noBrute, dast bool) (pipeline.Template, error) {
	stages := []pipeline.StageTemplate{
		stage("subdomain", pipeline.CapSubdomain, target("")),
		stage("brute", pipeline.CapGenerate, target("targets_to_resolve_names"), edge("subdomain", "subdomain_records_to_resolve_names")),
		stage("resolve", pipeline.CapResolve, target("targets_to_resolve_names"), edge("subdomain", "subdomain_records_to_resolve_names"), edge("brute", "subdomain_records_to_resolve_names")),
		continueOnFailure(optional(stage("archive", pipeline.CapURLHistory, target("")))),
		stage("http", pipeline.CapHTTPProbe, target("targets_to_probe_targets"), edge("resolve", "resolve_records_to_probe_targets"), edge("archive", "archive_records_to_probe_targets")),
		stage("tls", pipeline.CapTLSInspect, edge("http", "probe_records_to_tls_hosts")),
		stage("san_resolve", pipeline.CapResolve, edge("tls", "tls_records_to_resolve_names")),
		stage("san_http", pipeline.CapHTTPProbe, edge("san_resolve", "resolve_records_to_probe_targets")),
		optional(stage("takeover", pipeline.CapTakeover, edge("resolve", ""), edge("san_resolve", ""))),
	}
	vulnInputs := []pipeline.InputEdge{
		edge("http", "probe_records_to_vuln_targets"),
		edge("san_http", "probe_records_to_vuln_targets"),
	}
	if dast {
		stages = append(stages, optional(stage("crawl", pipeline.CapCrawl,
			edge("http", "probe_records_to_crawl_roots"),
			edge("san_http", "probe_records_to_crawl_roots"))))
		stages = append(stages, withStageOptions(stage("api", pipeline.CapAPIExtract,
			edge("crawl", ""),
			edge("http", "probe_records_to_crawl_records"),
			edge("san_http", "probe_records_to_crawl_records")), map[string]any{"secrets": false}))
		// Same bounded api feedback chain as web/full: JS domains resolve
		// once, endpoint candidates get a liveness probe — once, optional,
		// with no edge returning to an earlier stage. The vuln inputs below
		// are unchanged: api_http records stay ordinary probe findings.
		stages = append(stages, optional(stage("api_resolve", pipeline.CapResolve, edge("api", "domain_records_to_resolve_names"))))
		stages = append(stages, optional(stage("api_http", pipeline.CapHTTPProbe,
			edge("api", "api_records_to_probe_targets"),
			edge("api_resolve", "resolve_records_to_probe_targets"))))
		stages = append(stages, continueOnFailure(optional(stage("sensitive", pipeline.CapSensitiveScan,
			edge("http", "probe_records_to_sensitive_targets"),
			edge("san_http", "probe_records_to_sensitive_targets"),
			edge("crawl", "crawl_records_to_sensitive_targets")))))
		vulnInputs = append([]pipeline.InputEdge{edge("crawl", "crawl_records_to_vuln_targets")}, vulnInputs...)
	}
	stages = append(stages, stage("vuln", pipeline.CapVulnScan, vulnInputs...))
	if noBrute {
		stages = withoutBrute(stages)
	}
	tmpl := pipeline.Template{Name: StrategyVuln, Stages: stages}
	if err := pipeline.ValidateTemplate(tmpl); err != nil {
		return pipeline.Template{}, fmt.Errorf("validate %s recipe: %w", StrategyVuln, err)
	}
	return tmpl, nil
}

func withoutBrute(stages []pipeline.StageTemplate) []pipeline.StageTemplate {
	out := make([]pipeline.StageTemplate, 0, len(stages))
	for _, st := range stages {
		if st.Name == "brute" {
			continue
		}
		inputs := make([]pipeline.InputEdge, 0, len(st.Inputs))
		for _, in := range st.Inputs {
			if in.From != "brute" {
				inputs = append(inputs, in)
			}
		}
		st.Inputs = inputs
		out = append(out, st)
	}
	return out
}

// withStageOptions attaches capability-option overrides to a recipe stage
// (compile-time whitelist validated; see pipeline.ValidateOptions).
func withStageOptions(stage pipeline.StageTemplate, opts map[string]any) pipeline.StageTemplate {
	stage.Options = opts
	return stage
}
