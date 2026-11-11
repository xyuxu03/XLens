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

// Template returns a linear recipe for a core discovery strategy. SAN
// expansion is represented by explicit san_* stages and therefore executes at
// most once; no stage carries a feedback edge or feedback policy.
func Template(strategy string, noBrute bool) (pipeline.Template, error) {
	var stages []pipeline.StageTemplate
	switch strategy {
	case StrategyFull:
		stages = []pipeline.StageTemplate{
			stage("subdomain", pipeline.CapSubdomain, target("")),
			stage("brute", pipeline.CapGenerate, target("targets_to_resolve_names"), edge("subdomain", "subdomain_records_to_resolve_names")),
			stage("resolve", pipeline.CapResolve, target("targets_to_resolve_names"), edge("subdomain", "subdomain_records_to_resolve_names"), edge("brute", "subdomain_records_to_resolve_names")),
			stage("port", pipeline.CapPortScan, target("targets_to_port_targets"), edge("resolve", "resolve_records_to_port_targets")),
			stage("fingerprint", pipeline.CapServiceFP, edge("port", "")),
			stage("http", pipeline.CapHTTPProbe, target("targets_to_probe_urls"), edge("port", "port_records_to_probe_targets")),
			stage("tls", pipeline.CapTLSInspect, edge("port", "port_records_to_tls_hosts")),
			stage("san_resolve", pipeline.CapResolve, edge("tls", "tls_records_to_resolve_names")),
			stage("san_port", pipeline.CapPortScan, edge("san_resolve", "resolve_records_to_port_targets")),
			stage("san_http", pipeline.CapHTTPProbe, edge("san_port", "port_records_to_probe_targets")),
			optional(stage("crawl", pipeline.CapCrawl, edge("http", "probe_records_to_crawl_roots"), edge("san_http", "probe_records_to_crawl_roots"))),
			optional(stage("api", pipeline.CapAPIExtract,
				edge("crawl", ""),
				edge("http", "probe_records_to_crawl_records"),
				edge("san_http", "probe_records_to_crawl_records"))),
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
			stage("http", pipeline.CapHTTPProbe, target("targets_to_probe_urls"), edge("resolve", "resolve_records_to_probe_targets")),
			stage("tls", pipeline.CapTLSInspect, edge("http", "probe_records_to_tls_hosts")),
			stage("san_resolve", pipeline.CapResolve, edge("tls", "tls_records_to_resolve_names")),
			stage("san_http", pipeline.CapHTTPProbe, edge("san_resolve", "resolve_records_to_probe_targets")),
			optional(stage("crawl", pipeline.CapCrawl, edge("http", "probe_records_to_crawl_roots"), edge("san_http", "probe_records_to_crawl_roots"))),
			optional(stage("api", pipeline.CapAPIExtract,
				edge("crawl", ""),
				edge("http", "probe_records_to_crawl_records"),
				edge("san_http", "probe_records_to_crawl_records"))),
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
		}
	case StrategyTLS:
		stages = []pipeline.StageTemplate{
			stage("resolve", pipeline.CapResolve, target("targets_to_resolve_names")),
			stage("tls", pipeline.CapTLSInspect, edge("resolve", "resolve_records_to_tls_hosts")),
			stage("san_resolve", pipeline.CapResolve, edge("tls", "tls_records_to_resolve_names")),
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
