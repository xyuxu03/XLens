// Package discovery exposes the user-facing strategy catalog. Core asset-recon
// strategies compile to fixed recon recipes: persisted phases execute in
// ordinal order and certificate SANs expand exactly once. The legacy feedback
// graph remains temporarily for the explicit vuln strategy only.
//
// Pipeline/Stage/Converter types are internal implementation details; users
// select a strategy and velocity, never an arbitrary pipeline.
package discovery

import (
	"fmt"

	"github.com/xyuxu/xlens/internal/recon"
	"github.com/xyuxu/xlens/internal/scanner/pipeline"
)

// Params are user-tunable strategy controls. MaxRounds/MaxJobsPerStage are
// legacy controls for vuln only; fixed asset-recon recipes reject them rather
// than silently ignoring an operator's setting.
type Params struct {
	// MaxRounds caps feedback re-opens per stage (chain depth).
	MaxRounds int `json:"max_rounds,omitempty"`
	// MaxJobsPerStage caps the jobs a stage may enqueue across feedback
	// rounds (resource ceiling; 0 = strategy default).
	MaxJobsPerStage int `json:"max_jobs_per_stage,omitempty"`
	// Tags selects the nuclei template tags (vuln strategy only; empty = the
	// curated unauthorized/exposure presets below).
	Tags []string `json:"tags,omitempty"`
	// Severities filters nuclei severities (vuln strategy only; empty = no
	// filter, low-severity exposure findings stay visible).
	Severities []string `json:"severities,omitempty"`
	// NoBrute skips the active subdomain bruteforce stage (it is on by
	// default in the subdomain/web/full/vuln strategies).
	NoBrute bool `json:"no_brute,omitempty"`
	// Dast (vuln strategy only) appends the nuclei DAST/fuzzing template set
	// (sqli/xss/ssrf/ssti/injection…) to the tag list and feeds crawl-
	// discovered URLs (which carry query params) to the vuln stage, so deep
	// injection checks actually have parameters to fuzz. Curated tags are
	// kept; this is additive unless Tags is also set.
	Dast bool `json:"dast,omitempty"`
}

// DefaultVulnTags are the curated nuclei tag presets for the vuln strategy.
// Broadened (2026-10): previously only unauth/exposure/misconfig/default-login
// (~537/14132 templates), which excluded CVE templates and tech/discovery
// detection — actuator endpoints, Spring CVEs, etc. were silently skipped.
// Now includes cve (the bulk of ARL's `-tags cve` coverage) plus takeover
// (subdomain takeover). An empty slice = no tag filter = run all templates.
var DefaultVulnTags = []string{
	"cve", "unauth", "exposure", "misconfig", "default-login", "takeover",
}

// DefaultVulnSeverities are the default severity levels for the vuln strategy.
// Matches ARL's `-severity low,medium,high,critical` — info-severity pure
// fingerprint/detection templates are excluded to keep noise down, but all
// real vulnerability severities are covered. Empty = no severity filter.
var DefaultVulnSeverities = []string{"low", "medium", "high", "critical"}

// Strategy describes one discovery strategy.
type Strategy struct {
	Name        string
	Title       string
	Description string
	// Defaults are the parameter fallbacks for this strategy.
	Defaults Params
	// build materializes the strategy into a validated template.
	build func(p Params) pipeline.Template
}

// fb is shorthand for a feedback edge.
func fb(from, convert string) pipeline.InputEdge {
	return pipeline.InputEdge{From: from, Convert: convert, Feedback: true}
}

// pol builds a feedback policy for params (with strategy defaults applied).
func pol(p, def Params) *pipeline.FeedbackPolicy {
	rounds := p.MaxRounds
	if rounds <= 0 {
		rounds = def.MaxRounds
	}
	budget := p.MaxJobsPerStage
	if budget <= 0 {
		budget = def.MaxJobsPerStage
	}
	return &pipeline.FeedbackPolicy{Enabled: true, MaxRounds: rounds, Budget: budget}
}

var strategies = map[string]Strategy{
	// Subdomain discovery: enumerate subdomains, resolve them, and grow the
	// subdomain set via certificate SANs (tls → resolve feedback).
	"subdomain": {
		Name:        "subdomain",
		Title:       "子域名发现",
		Description: "子域名枚举 + 主动子域爆破（alterx 置换增强）→ DNS 解析 → 证书 SAN 反哺扩展子域集（不扫端口、不爬取）",
		Defaults:    Params{MaxRounds: 3, MaxJobsPerStage: 500},
		build: func(p Params) pipeline.Template {
			d := Params{MaxRounds: 3, MaxJobsPerStage: 500}
			return pipeline.Template{
				Name: "subdomain",
				Stages: []pipeline.StageTemplate{
					{Name: "subdomain", Capability: pipeline.CapSubdomain, Inputs: []pipeline.InputEdge{{From: pipeline.TargetSetSource}}},
					{Name: "brute", Capability: pipeline.CapGenerate, Inputs: []pipeline.InputEdge{
						{From: pipeline.TargetSetSource, Convert: "targets_to_resolve_names"},
						{From: "subdomain", Convert: "subdomain_records_to_resolve_names"},
					}},
					{Name: "resolve", Capability: pipeline.CapResolve, Feedback: pol(p, d), Inputs: []pipeline.InputEdge{
						{From: "subdomain", Convert: "subdomain_records_to_resolve_names"},
						// Brute is a REQUIRED core producer: resolve waits for
						// it to finish, so the full dictionary candidate set is
						// consumed instead of being orphaned by an early done.
						{From: "brute", Convert: "subdomain_records_to_resolve_names"},
						fb("tls", "tls_records_to_resolve_names"),
					}},
					{Name: "tls", Capability: pipeline.CapTLSInspect, Feedback: pol(p, d), Inputs: []pipeline.InputEdge{
						fb("resolve", "resolve_records_to_tls_hosts"),
					}},
				},
			}
		},
	},
	// Web asset discovery (the "no port scan" web path): subdomains → DNS →
	// direct HTTP probe on common web ports → TLS/crawl/API on live hosts.
	"web": {
		Name:        "web",
		Title:       "Web 资产发现",
		Description: "子域名枚举 + 主动子域爆破 → DNS → HTTP 直探（80/443/8080/8443 + CDN 备用 Web 端口，不做端口扫描）→ TLS/爬取/Endpoint 与 API 提取/JS 秘密挖掘；证书 SAN 反哺新域名",
		Defaults:    Params{MaxRounds: 3, MaxJobsPerStage: 500},
		build: func(p Params) pipeline.Template {
			d := Params{MaxRounds: 3, MaxJobsPerStage: 500}
			return pipeline.Template{
				Name: "web",
				Stages: []pipeline.StageTemplate{
					{Name: "subdomain", Capability: pipeline.CapSubdomain, Inputs: []pipeline.InputEdge{{From: pipeline.TargetSetSource}}},
					{Name: "brute", Capability: pipeline.CapGenerate, Inputs: []pipeline.InputEdge{
						{From: pipeline.TargetSetSource, Convert: "targets_to_resolve_names"},
						{From: "subdomain", Convert: "subdomain_records_to_resolve_names"},
					}},
					{Name: "resolve", Capability: pipeline.CapResolve, Feedback: pol(p, d), Inputs: []pipeline.InputEdge{
						{From: "subdomain", Convert: "subdomain_records_to_resolve_names"},
						// Resolve waits for the required brute stage; late
						// candidates therefore cannot be orphaned.
						{From: "brute", Convert: "subdomain_records_to_resolve_names"},
						fb("tls", "tls_records_to_resolve_names"),
						fb("api", "domain_records_to_resolve_names"),
					}},
					{Name: "http", Capability: pipeline.CapHTTPProbe, Feedback: pol(p, d), Inputs: []pipeline.InputEdge{
						fb("resolve", "resolve_records_to_probe_targets"),
					}},
					{Name: "tls", Capability: pipeline.CapTLSInspect, Feedback: pol(p, d), Inputs: []pipeline.InputEdge{
						fb("http", "probe_records_to_tls_hosts"),
					}},
					{Name: "crawl", Capability: pipeline.CapCrawl, Optional: true, Feedback: pol(p, d), Inputs: []pipeline.InputEdge{
						fb("http", "probe_records_to_crawl_roots"),
					}},
					{Name: "api", Capability: pipeline.CapAPIExtract, Optional: true, Feedback: pol(p, d), Inputs: []pipeline.InputEdge{
						fb("crawl", ""),
					}},
					// Directory/content fuzzing: optional, fed by the
					// in-process fuzzer (adapters.fuzz). The executor is
					// dropped when fuzz is disabled, so this stage no-ops.
					{Name: "fuzz", Capability: pipeline.CapFuzz, Optional: true, Feedback: pol(p, d), Inputs: []pipeline.InputEdge{
						fb("http", "probe_records_to_fuzz_roots"),
					}},
				},
			}
		},
	},
	// Network asset discovery: targets (ip/cidr/domain) → DNS → port scan →
	// service fingerprint + http/tls on open ports.
	"network": {
		Name:        "network",
		Title:       "网络资产发现",
		Description: "IP/CIDR/域名 → DNS 解析 → 端口扫描 → 开放端口协议指纹（SSH/数据库/中间件等非 HTTP 服务）+ HTTP/TLS 识别",
		Defaults:    Params{MaxRounds: 2, MaxJobsPerStage: 1000},
		build: func(p Params) pipeline.Template {
			d := Params{MaxRounds: 2, MaxJobsPerStage: 1000}
			return pipeline.Template{
				Name: "network",
				Stages: []pipeline.StageTemplate{
					{Name: "resolve", Capability: pipeline.CapResolve, Inputs: []pipeline.InputEdge{
						{From: pipeline.TargetSetSource, Convert: "targets_to_resolve_names"},
					}},
					{Name: "port", Capability: pipeline.CapPortScan, Feedback: pol(p, d), Inputs: []pipeline.InputEdge{
						{From: pipeline.TargetSetSource, Convert: "targets_to_port_targets"},
						fb("resolve", "resolve_records_to_port_targets"),
					}},
					{Name: "fingerprint", Capability: pipeline.CapServiceFP, Feedback: pol(p, d), Inputs: []pipeline.InputEdge{
						fb("port", ""),
					}},
					{Name: "http", Capability: pipeline.CapHTTPProbe, Feedback: pol(p, d), Inputs: []pipeline.InputEdge{
						fb("resolve", "resolve_records_to_probe_targets"),
						fb("port", "port_records_to_probe_targets"),
					}},
					{Name: "tls", Capability: pipeline.CapTLSInspect, Feedback: pol(p, d), Inputs: []pipeline.InputEdge{
						fb("port", "port_records_to_tls_hosts"),
					}},
				},
			}
		},
	},
	// Full discovery: everything above chained (subdomain → dns → port →
	// fingerprint/http/tls → crawl → api) with SAN feedback and optional ASN
	// expansion.
	"full": {
		Name:        "full",
		Title:       "全面资产发现",
		Description: "子域名枚举 + 主动子域爆破 → DNS → 端口 → 协议指纹 + HTTP/TLS → 爬取/Endpoint/API/JS 秘密 + 证书 SAN 反哺 + ASN 扩展（可选）。仅做资产发现；漏洞检测请显式选择 vuln 策略。",
		Defaults:    Params{MaxRounds: 4, MaxJobsPerStage: 2000},
		build: func(p Params) pipeline.Template {
			d := Params{MaxRounds: 4, MaxJobsPerStage: 2000}
			return pipeline.Template{
				Name: "full",
				Stages: []pipeline.StageTemplate{
					{Name: "subdomain", Capability: pipeline.CapSubdomain, Inputs: []pipeline.InputEdge{{From: pipeline.TargetSetSource}}},
					{Name: "brute", Capability: pipeline.CapGenerate, Inputs: []pipeline.InputEdge{
						{From: pipeline.TargetSetSource, Convert: "targets_to_resolve_names"},
						{From: "subdomain", Convert: "subdomain_records_to_resolve_names"},
					}},
					{Name: "resolve", Capability: pipeline.CapResolve, Feedback: pol(p, d), Inputs: []pipeline.InputEdge{
						{From: "subdomain", Convert: "subdomain_records_to_resolve_names"},
						// Resolve waits for the required brute stage; late
						// candidates therefore cannot be orphaned.
						{From: "brute", Convert: "subdomain_records_to_resolve_names"},
						fb("tls", "tls_records_to_resolve_names"),
						fb("api", "domain_records_to_resolve_names"),
					}},
					{Name: "port", Capability: pipeline.CapPortScan, Feedback: pol(p, d), Inputs: []pipeline.InputEdge{
						{From: pipeline.TargetSetSource, Convert: "targets_to_port_targets"},
						fb("resolve", "resolve_records_to_port_targets"),
					}},
					{Name: "fingerprint", Capability: pipeline.CapServiceFP, Feedback: pol(p, d), Inputs: []pipeline.InputEdge{
						fb("port", ""),
					}},
					{Name: "http", Capability: pipeline.CapHTTPProbe, Feedback: pol(p, d), Inputs: []pipeline.InputEdge{
						fb("resolve", "resolve_records_to_probe_targets"),
						fb("port", "port_records_to_probe_targets"),
						// Probe resolved NAMES directly (SNI/Host correct) —
						// port records alone lose the name→vhost mapping and
						// silently drop every name-based HTTPS site.
						fb("resolve", "resolve_records_to_probe_targets"),
					}},
					{Name: "tls", Capability: pipeline.CapTLSInspect, Feedback: pol(p, d), Inputs: []pipeline.InputEdge{
						fb("port", "port_records_to_tls_hosts"),
						fb("resolve", "resolve_records_to_tls_hosts"),
					}},
					{Name: "crawl", Capability: pipeline.CapCrawl, Optional: true, Feedback: pol(p, d), Inputs: []pipeline.InputEdge{
						fb("http", "probe_records_to_crawl_roots"),
					}},
					{Name: "api", Capability: pipeline.CapAPIExtract, Optional: true, Feedback: pol(p, d), Inputs: []pipeline.InputEdge{
						fb("crawl", ""),
					}},
					{Name: "fuzz", Capability: pipeline.CapFuzz, Optional: true, Feedback: pol(p, d), Inputs: []pipeline.InputEdge{
						fb("http", "probe_records_to_fuzz_roots"),
					}},
					{Name: "asn", Capability: pipeline.CapASNResolve, Optional: true, Inputs: []pipeline.InputEdge{
						{From: "resolve", Convert: "resolve_records_to_asn_targets"},
					}},
				},
			}
		},
	},
	// TLS/certificate discovery: resolve → cert inspect → SAN domains →
	// re-resolve loop (the certificate-centric feedback spiral).
	"tls": {
		Name:        "tls",
		Title:       "TLS/证书发现",
		Description: "DNS 解析 → 证书采集（CN/SAN/指纹）→ SAN 新域名反哺继续解析（不扫端口、不爬取）",
		Defaults:    Params{MaxRounds: 4, MaxJobsPerStage: 500},
		build: func(p Params) pipeline.Template {
			d := Params{MaxRounds: 4, MaxJobsPerStage: 500}
			return pipeline.Template{
				Name: "tls",
				Stages: []pipeline.StageTemplate{
					{Name: "resolve", Capability: pipeline.CapResolve, Feedback: pol(p, d), Inputs: []pipeline.InputEdge{
						{From: pipeline.TargetSetSource, Convert: "targets_to_resolve_names"},
						fb("tls", "tls_records_to_resolve_names"),
					}},
					{Name: "tls", Capability: pipeline.CapTLSInspect, Feedback: pol(p, d), Inputs: []pipeline.InputEdge{
						fb("resolve", "resolve_records_to_tls_hosts"),
					}},
				},
			}
		},
	},
	// Vulnerability discovery (D3): live web assets → nuclei with curated
	// tags (unauthorized access / exposure / default credentials); the tag
	// selection rides the job's capability-options snapshot (ADR 0008) and
	// is injected by the service layer from Params.Tags / DefaultVulnTags.
	"vuln": {
		Name:        "vuln",
		Title:       "漏洞发现",
		Description: "子域名枚举 + 主动子域爆破 → DNS → HTTP 直探 → 存活 Web 资产上运行 nuclei 漏洞扫描（CVE/未授权/暴露面/默认口令/子域接管；高级面板可自选 tag 与 severity；dast=true 追加 DAST/fuzzing 模板并用爬取到的带参 URL 做深度注入检测）；证书 SAN 反哺扩展",
		Defaults:    Params{MaxRounds: 2, MaxJobsPerStage: 200},
		build: func(p Params) pipeline.Template {
			d := Params{MaxRounds: 2, MaxJobsPerStage: 200}
			stages := []pipeline.StageTemplate{
				{Name: "subdomain", Capability: pipeline.CapSubdomain, Inputs: []pipeline.InputEdge{{From: pipeline.TargetSetSource}}},
				{Name: "brute", Capability: pipeline.CapGenerate, Inputs: []pipeline.InputEdge{
					{From: pipeline.TargetSetSource, Convert: "targets_to_resolve_names"},
					{From: "subdomain", Convert: "subdomain_records_to_resolve_names"},
				}},
				{Name: "resolve", Capability: pipeline.CapResolve, Feedback: pol(p, d), Inputs: []pipeline.InputEdge{
					{From: "subdomain", Convert: "subdomain_records_to_resolve_names"},
					// Resolve waits for the required brute stage; every
					// generated dictionary candidate is consumed before the
					// web chain proceeds.
					{From: "brute", Convert: "subdomain_records_to_resolve_names"},
					fb("tls", "tls_records_to_resolve_names"),
				}},
				{Name: "http", Capability: pipeline.CapHTTPProbe, Feedback: pol(p, d), Inputs: []pipeline.InputEdge{
					{From: pipeline.TargetSetSource, Convert: "targets_to_probe_targets"},
					fb("resolve", "resolve_records_to_probe_targets"),
				}},
				{Name: "tls", Capability: pipeline.CapTLSInspect, Feedback: pol(p, d), Inputs: []pipeline.InputEdge{
					fb("http", "probe_records_to_tls_hosts"),
				}},
			}
			// DAST: crawl first so the vuln stage gets parameterized URLs,
			// not just the probed roots (fuzzing without params is weak).
			vulnInputs := []pipeline.InputEdge{
				fb("http", "probe_records_to_vuln_targets"),
			}
			if p.Dast {
				stages = append(stages, pipeline.StageTemplate{
					Name: "crawl", Capability: pipeline.CapCrawl, Optional: true, Feedback: pol(p, d),
					Inputs: []pipeline.InputEdge{fb("http", "probe_records_to_crawl_roots")},
				})
				vulnInputs = append([]pipeline.InputEdge{fb("crawl", "crawl_records_to_vuln_targets")}, vulnInputs...)
			}
			stages = append(stages, pipeline.StageTemplate{
				Name: "vuln", Capability: pipeline.CapVulnScan, Feedback: pol(p, d), Inputs: vulnInputs,
			})
			return pipeline.Template{Name: "vuln", Stages: stages}
		},
	},
}

// ByName returns a strategy descriptor by name.
func ByName(name string) (Strategy, bool) {
	s, ok := strategies[name]
	return s, ok
}

// List returns the strategy descriptors (sorted by name).
func List() []Strategy {
	out := make([]Strategy, 0, len(strategies))
	for _, s := range strategies {
		out = append(out, Strategy{Name: s.Name, Title: s.Title, Description: s.Description, Defaults: s.Defaults})
	}
	// deterministic order for REST/MCP output
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j].Name < out[i].Name {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

// Template materializes a strategy into a validated pipeline template. The
// template's feedback policies carry the effective params (user overrides
// merged into the strategy defaults); no_brute drops the active subdomain
// bruteforce stage and its consumer edges.
func Template(name string, p Params) (pipeline.Template, error) {
	// Core recon strategies use fixed, bounded recipes. The legacy graph
	// builder remains temporarily for the explicit vuln strategy only.
	if name != "vuln" {
		if _, ok := strategies[name]; ok {
			if p.MaxRounds != 0 || p.MaxJobsPerStage != 0 {
				return pipeline.Template{}, fmt.Errorf("strategy %q uses a fixed recipe; max_rounds and max_jobs_per_stage apply only to the legacy vuln strategy", name)
			}
			return recon.Template(name, p.NoBrute)
		}
	}
	s, ok := strategies[name]
	if !ok {
		return pipeline.Template{}, fmt.Errorf("unknown discovery strategy %q", name)
	}
	t := s.build(p)
	if p.NoBrute {
		dropBrute(&t)
	}
	if err := pipeline.ValidateTemplate(t); err != nil {
		return pipeline.Template{}, fmt.Errorf("strategy %q: %w", name, err)
	}
	return t, nil
}

// dropBrute removes the bruteforce stage and every edge consuming it.
func dropBrute(t *pipeline.Template) {
	stages := make([]pipeline.StageTemplate, 0, len(t.Stages))
	for _, st := range t.Stages {
		if st.Name == "brute" {
			continue
		}
		ins := st.Inputs[:0:0]
		for _, e := range st.Inputs {
			if e.From != "brute" {
				ins = append(ins, e)
			}
		}
		st.Inputs = ins
		stages = append(stages, st)
	}
	t.Stages = stages
}

// StrategyNames lists the strategy names (used to tag discovery scans).
func StrategyNames() []string {
	out := make([]string, 0, len(strategies))
	for name := range strategies {
		out = append(out, name)
	}
	return out
}

// IsStrategy reports whether name is a discovery strategy (discovery scans
// carry the strategy name in the scan's pipeline field).
func IsStrategy(name string) bool {
	_, ok := strategies[name]
	return ok
}
