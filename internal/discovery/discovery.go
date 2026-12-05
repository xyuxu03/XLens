// Package discovery exposes the user-facing strategy catalog. Every strategy
// — including the vulnerability strategy — compiles to a fixed recon recipe
// (internal/recon): persisted phases execute in ordinal order and certificate
// SANs expand exactly once. There is no legacy feedback graph and no
// user-defined pipeline path anymore.
//
// Pipeline/Stage/Converter types are internal implementation details; users
// select a strategy and velocity, never an arbitrary pipeline.
package discovery

import (
	"fmt"

	"github.com/xyuxu/xlens/internal/recon"
	"github.com/xyuxu/xlens/internal/scanner/pipeline"
)

// Params are the user-tunable strategy controls. The legacy feedback knobs
// (max_rounds / max_jobs_per_stage) are gone with the feedback executor:
// recipes are fixed, so there is nothing for them to tune. Fixed recipes
// reject requests carrying them (strict decode) instead of silently ignoring
// an operator's setting.
type Params struct {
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
}

var strategies = map[string]Strategy{
	"subdomain": {
		Name:        "subdomain",
		Title:       "子域名发现",
		Description: "只做子域名枚举、主动爆破与 DNS 解析，并用证书 SAN 扩一轮；不扫端口、不爬取。",
		Defaults:    Params{},
	},
	"web": {
		Name:        "web",
		Title:       "Web 资产发现",
		Description: "在常见 Web 端口上探测存活站点，再爬取 URL、提取 Endpoint/API 与 JS 信息；不扫非 Web 端口。",
		Defaults:    Params{},
	},
	"network": {
		Name:        "network",
		Title:       "网络资产发现",
		Description: "对 IP/CIDR 做端口扫描和协议指纹，识别 SSH/数据库/中间件等非 HTTP 服务，同时做 HTTP/TLS 识别。",
		Defaults:    Params{},
	},
	"full": {
		Name:        "full",
		Title:       "全面资产发现",
		Description: "完整资产采集：子域、DNS、端口、指纹、HTTP/TLS、爬取、Endpoint/API/JS、证书 SAN，可选 ASN、目录 fuzz 与轻量 nuclei 巡检；不含 DAST 注入检测，需要时请选择漏洞发现。",
		Defaults:    Params{},
	},
	"tls": {
		Name:        "tls",
		Title:       "TLS/证书发现",
		Description: "只做 DNS 解析与证书采集（CN/SAN/指纹），用证书 SAN 继续扩线；不扫端口、不爬取。",
		Defaults:    Params{},
	},
	// Vulnerability discovery (D3): live web assets → nuclei with curated
	// tags (unauthorized access / exposure / default credentials); the tag
	// selection rides the job's capability-options snapshot (ADR 0008) and
	// is injected by the service layer from Params.Tags / DefaultVulnTags.
	"vuln": {
		Name:        "vuln",
		Title:       "漏洞发现",
		Description: "在存活 Web 资产上运行 nuclei 漏洞模板（CVE/未授权/暴露面/默认口令/子域接管）。开启 DAST 后先爬取带参 URL，再执行 nuclei 注入模板（sqli/xss/ssrf 等），需要模板库包含 dast 模板。",
		Defaults:    Params{},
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

// Template materializes a strategy into a validated fixed recipe from
// internal/recon. The recipe's stages execute in ordinal order; no_brute
// drops the active subdomain bruteforce stage and its consumer edges; the
// vuln strategy additionally honors the dast flag (crawl feeding the nuclei
// stage).
func Template(name string, p Params) (pipeline.Template, error) {
	if _, ok := strategies[name]; !ok {
		return pipeline.Template{}, fmt.Errorf("unknown discovery strategy %q", name)
	}
	if name == recon.StrategyVuln {
		return recon.VulnTemplate(p.NoBrute, p.Dast)
	}
	return recon.Template(name, p.NoBrute)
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
