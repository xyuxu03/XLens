// Package policy defines the XLens ScanPolicy four-way model (Execution /
// Capability / Target / Pipeline), the built-in presets and the resolution
// order preset → pipeline default → request override.
//
// The policy expresses XLens semantics only; it never maps ProjectDiscovery
// CLI flags (that is the adapter's job, see ADR 0001 / architecture §5.3).
package policy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Preset names.
const (
	PresetStealth    = "stealth"
	PresetNormal     = "normal"
	PresetAggressive = "aggressive"
	PresetCustom     = "custom"
)

// Scope enforcement modes.
const (
	ScopeStrict = "strict"
	ScopeDetect = "detect"
)

// Pause modes.
const (
	PauseDrain    = "drain"
	PauseGraceful = "graceful"
)

// ScanPolicy is the four-way policy. Execution and Capability are keyed by
// capability name / typed per capability respectively.
type ScanPolicy struct {
	Name        string                     `json:"name"`
	ProxyURL    string                     `json:"proxy_url,omitempty"`   // scan-level outbound proxy (ADR 0008)
	Enforcement *Enforcement               `json:"enforcement,omitempty"` // platform-stamped scope+egress (not user-settable)
	Auth        AuthOptions                `json:"auth,omitempty"`        // project auth material (headers/cookies)
	Execution   map[string]ExecutionPolicy `json:"execution,omitempty"`
	Capability  CapabilityOptions          `json:"capability"`
	Target      TargetPolicy               `json:"target"`
	Pipeline    PipelineOptions            `json:"pipeline"`
}

// AuthOptions is the HTTP authentication material applied to every web-facing
// capability (http_probe, crawl, vuln_scan, api_extract). It lets scans reach
// authenticated/behind-login assets — without it a session-protected SPA looks
// like an empty shell. Headers are extra request headers (e.g. X-API-Key);
// Cookies is a raw Cookie header value ("a=1; b=2"). Both are stamped into the
// job policy snapshot by the planner and honored by the adapters.
type AuthOptions struct {
	Headers map[string]string `json:"headers,omitempty"`
	Cookies string            `json:"cookies,omitempty"`
}

// Empty reports whether there is nothing to apply.
func (a AuthOptions) Empty() bool { return len(a.Headers) == 0 && strings.TrimSpace(a.Cookies) == "" }

// HeaderPairs renders the auth material as "Key: Value" strings for engines
// that take a header list (katana/httpx/nuclei -H). Keys are sorted for
// deterministic snapshots/tests; the Cookie value is emitted last.
func (a AuthOptions) HeaderPairs() []string {
	if a.Empty() {
		return nil
	}
	keys := make([]string, 0, len(a.Headers))
	for k := range a.Headers {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]string, 0, len(keys)+1)
	for _, k := range keys {
		if v := strings.TrimSpace(a.Headers[k]); v != "" {
			out = append(out, k+": "+v)
		}
	}
	if c := strings.TrimSpace(a.Cookies); c != "" {
		out = append(out, "Cookie: "+c)
	}
	return out
}

// ExecutionPolicy carries scheduling/velocity semantics only, per capability.
type ExecutionPolicy struct {
	Concurrency int           `json:"concurrency,omitempty"`
	QPS         float64       `json:"qps,omitempty"`
	PPS         int           `json:"pps,omitempty"`
	Timeout     time.Duration `json:"timeout,omitempty"`
	Retry       int           `json:"retry,omitempty"`
	BatchSize   int           `json:"batch_size,omitempty"`
	Delay       time.Duration `json:"delay,omitempty"`
	// ProxyURL is the effective outbound proxy for the job (copied from the
	// scan-level policy by the planner; engines honor it per ADR 0008).
	ProxyURL string `json:"proxy_url,omitempty"`
}

// CapabilityOptions is the strongly typed per-capability option schema owned by
// the capability registry.
type CapabilityOptions struct {
	Subdomain  SubdomainOptions  `json:"subdomain"`
	DNS        DNSOptions        `json:"dns"`
	Port       PortOptions       `json:"port"`
	HTTP       HTTPOptions       `json:"http"`
	TLS        TLSOptions        `json:"tls"`
	Crawl      CrawlOptions      `json:"crawl"`
	Extract    ExtractOptions    `json:"extract"`
	Vuln       VulnOptions       `json:"vuln"`
	Bruteforce BruteforceOptions `json:"bruteforce"`
	Fuzz       FuzzOptions       `json:"fuzz"`
}

type SubdomainOptions struct {
	Sources        []string `json:"sources,omitempty"`
	ExcludeSources []string `json:"exclude_sources,omitempty"`
	Recursive      bool     `json:"recursive,omitempty"`
}

type DNSOptions struct {
	Resolvers    []string `json:"resolvers,omitempty"`
	Types        []string `json:"types,omitempty"`
	DropWildcard bool     `json:"drop_wildcard,omitempty"`
	CDNCheck     bool     `json:"cdn_check,omitempty"`
}

type PortOptions struct {
	Ports        string   `json:"ports,omitempty"`
	TopPorts     string   `json:"top_ports,omitempty"`
	Mode         string   `json:"mode,omitempty"` // connect|syn
	ExcludeHosts []string `json:"exclude_hosts,omitempty"`
}

type HTTPOptions struct {
	TechDetect      bool              `json:"tech_detect,omitempty"`
	FollowRedirects bool              `json:"follow_redirects,omitempty"`
	Headers         map[string]string `json:"headers,omitempty"`
	Proxy           string            `json:"proxy,omitempty"`
	CDNDetect       bool              `json:"cdn_detect,omitempty"`
}

type TLSOptions struct {
	Mode string `json:"mode,omitempty"`
	SNI  string `json:"sni,omitempty"`
}

type CrawlOptions struct {
	Depth      int      `json:"depth,omitempty"`
	RateLimit  int      `json:"rate_limit,omitempty"`
	OutOfScope []string `json:"out_of_scope,omitempty"`
	// JSExtract scrapes endpoints from JS bodies (overlay: bool can only
	// be turned on, never off).
	JSExtract bool `json:"js_extract,omitempty"`
	// JSLuice enables the deeper jsluice parser (overlay: on-only).
	JSLuice bool `json:"jsluice,omitempty"`
	// AutomaticFormFill submits forms (overlay: on-only; off by default).
	AutomaticFormFill bool `json:"automatic_form_fill,omitempty"`
	// MaxPages / MaxResults / MaxBodyBytes bound a crawl (zero = platform
	// default).
	MaxPages     int   `json:"max_pages,omitempty"`
	MaxResults   int   `json:"max_results,omitempty"`
	MaxBodyBytes int64 `json:"max_body_bytes,omitempty"`
	// KnownFiles: "", "robots", "sitemap", "all" (empty = platform default).
	KnownFiles string `json:"known_files,omitempty"`
	// FormExtraction extracts form elements as endpoints (bool on-only).
	FormExtraction bool `json:"form_extraction,omitempty"`
}

// ExtractOptions gates the M6 extractor registry. GraphQL introspection is a
// privileged operation and defaults to off (architecture §9).
type ExtractOptions struct {
	OpenAPI  bool `json:"openapi,omitempty"`
	GraphQL  bool `json:"graphql,omitempty"`
	JS       bool `json:"js,omitempty"`
	Forms    bool `json:"forms,omitempty"`
	Response bool `json:"response,omitempty"`
	Secrets  bool `json:"secrets,omitempty"`
}

// DefaultExtract enables everything except GraphQL introspection.
func DefaultExtract() ExtractOptions {
	return ExtractOptions{OpenAPI: true, JS: true, Forms: true, Response: true, Secrets: true}
}

type VulnOptions struct {
	Tags         []string `json:"tags,omitempty"`
	Severities   []string `json:"severities,omitempty"`
	TemplateDirs []string `json:"template_dirs,omitempty"`
}

// BruteforceOptions carries the subdomain brute-strategy switches (the
// words themselves come from the platform "subdomain-brute" dictionary via
// the adapter wrapper, never from the per-scan options) and the WEAK-PASSWORD
// brute opt-in gate consumed by the brute stage. Enabled defaults to false:
// credential brute-forcing never runs unless a scan policy explicitly turns
// it on.
type BruteforceOptions struct {
	// Enabled opts the scan's brute stage into weak-password brute-forcing
	// (default false). The dictionary is always the platform "weak-password"
	// dictionary — non-empty lists only.
	Enabled    bool `json:"enabled,omitempty"`
	UseMassdns bool `json:"use_massdns,omitempty"`
}

// FuzzOptions gates the directory/content fuzz stage (in-process fuzzer). The
// stage is optional in the web/full discovery strategies; these options
// override the platform defaults from adapters.fuzz at scan time. The
// wordlist is not an option: the dictionary adapter injects the platform
// "web-dir" dictionary (empty query wordlists fall back to the adapter's
// seed list).
type FuzzOptions struct {
	// Extensions appended to candidates (e.g. ".php,.bak").
	Extensions string `json:"extensions,omitempty"`
	// Threads per root (0 = platform default).
	Threads int `json:"threads,omitempty"`
	// MaxTimeSec per root (0 = platform default).
	MaxTimeSec int `json:"max_time_sec,omitempty"`
}

// TargetPolicy controls scope, sizes and expansion budgets.
type TargetPolicy struct {
	ScopeEnforcement string          `json:"scope_enforcement,omitempty"`
	MaxTargets       int             `json:"max_targets,omitempty"`
	ExpansionBudget  ExpansionBudget `json:"expansion_budget"`
	Include          []string        `json:"include,omitempty"`
	Exclude          []string        `json:"exclude,omitempty"`
}

// ExpansionBudget bounds the expansion of expansive targets (asn/cidr/range).
type ExpansionBudget struct {
	MaxTargets   int   `json:"max_targets,omitempty"`
	MaxAddresses int64 `json:"max_addresses,omitempty"`
	MaxPrefixes  int   `json:"max_prefixes,omitempty"`
}

// PipelineOptions controls lifecycle defaults.
type PipelineOptions struct {
	PauseMode string `json:"pause_mode,omitempty"`
}

// UnmarshalStrict decodes a ScanPolicy override with unknown-field rejection:
// a silently-swallowed typo (e.g. "http" instead of "capability.http") runs a
// scan with the wrong options without any signal (audit P1-4).
func UnmarshalStrict(raw []byte) (*ScanPolicy, error) {
	var p ScanPolicy
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return nil, fmt.Errorf("override: %w", err)
	}
	return &p, nil
}

// Snapshot serializes the policy for storage in scan.policy_snapshot.
func (p *ScanPolicy) Snapshot() (json.RawMessage, error) {
	b, err := json.Marshal(p)
	if err != nil {
		return nil, fmt.Errorf("marshal policy: %w", err)
	}
	return b, nil
}

// CapabilitySnapshot marshals the capability-specific options for one stage
// (e.g. HTTP tech_detect, port top-ports, vuln tags). The planner embeds it
// in the per-stage snapshot so executors overlay per-scan options onto their
// startup base query (audit P0-1).
func (p *ScanPolicy) CapabilitySnapshot(capability string) (json.RawMessage, error) {
	var v any
	switch capability {
	case "subdomain":
		v = p.Capability.Subdomain
	case "resolve":
		v = p.Capability.DNS
	case "port_scan":
		v = p.Capability.Port
	case "http_probe":
		v = p.Capability.HTTP
	case "tls_inspect":
		v = p.Capability.TLS
	case "crawl":
		v = p.Capability.Crawl
	case "vuln_scan":
		v = p.Capability.Vuln
	case "generate":
		v = p.Capability.Bruteforce
	case "brute":
		v = p.Capability.Bruteforce
	case "api_extract":
		v = p.Capability.Extract
	default:
		return nil, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("marshal capability options for %s: %w", capability, err)
	}
	return b, nil
}

// ---------------------------------------------------------------------------
// Scan-side enforcement (ADR 0008)
// ---------------------------------------------------------------------------

// Enforcement is the resolved, serializable scope + egress payload the
// planner stamps onto every stage snapshot: executors re-check targets
// before any packet leaves the platform (audit P0-2). Derived from the
// project by the service layer; never taken from user overrides.
type Enforcement struct {
	ScopeDomains   []string     `json:"scope_domains,omitempty"`
	ScopeCIDRs     []string     `json:"scope_cidrs,omitempty"`
	BlockedDomains []string     `json:"blocked_domains,omitempty"`
	Egress         *EgressRules `json:"egress,omitempty"`
}

// EgressRules is the resolved egress policy (project map + safe default
// applied), mirrored in a serializable form.
type EgressRules struct {
	DenyPrivate  bool     `json:"deny_private,omitempty"`
	DenyMetadata bool     `json:"deny_metadata,omitempty"`
	AllowCIDRs   []string `json:"allow_cidrs,omitempty"`
	DenyCIDRs    []string `json:"deny_cidrs,omitempty"`
}

// Validate checks structural invariants. Capability-name validation against the
// pipeline registry is done by the planner (avoids a policy→pipeline import).
func (p *ScanPolicy) Validate() error {
	if p == nil {
		return fmt.Errorf("nil policy")
	}
	switch p.Target.ScopeEnforcement {
	case "", ScopeStrict, ScopeDetect:
	default:
		return fmt.Errorf("bad scope_enforcement %q", p.Target.ScopeEnforcement)
	}
	switch p.Pipeline.PauseMode {
	case "", PauseDrain, PauseGraceful:
	default:
		return fmt.Errorf("bad pause_mode %q", p.Pipeline.PauseMode)
	}
	if p.Target.MaxTargets < 0 {
		return fmt.Errorf("max_targets must be >= 0")
	}
	if b := p.Target.ExpansionBudget; b.MaxTargets < 0 || b.MaxAddresses < 0 || b.MaxPrefixes < 0 {
		return fmt.Errorf("expansion budget must be >= 0")
	}
	for name, e := range p.Execution {
		if e.Concurrency < 0 {
			return fmt.Errorf("execution.%s.concurrency must be >= 0", name)
		}
		if e.QPS < 0 || e.PPS < 0 || e.Retry < 0 || e.BatchSize < 0 || e.Delay < 0 || e.Timeout < 0 {
			return fmt.Errorf("execution.%s: negative value", name)
		}
	}
	return nil
}
