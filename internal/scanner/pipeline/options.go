package pipeline

import (
	"fmt"
	"sort"
	"strings"
)

// OptionField describes one overridable capability option in the pipeline
// spec's `options` block. The whitelist deliberately excludes anything that
// would let a spec widen the scan-side boundary (proxy, scope, resolvers) or
// reach server-local files — PD parameters never leak out of the adapter
// (ADR 0004/0010).
type OptionField struct {
	Kind string // string|int|number|bool|strings|string_map
	Desc string
}

// Diagnostic is a structured validation finding from ValidateOptions —
// human- and agent-actionable (unknown keys carry candidate suggestions so
// a typo or a corrected retry can self-correct). The arbitrary-Spec compiler that
// used to produce Diagnostics was removed with the custom-pipeline surface;
// option validation is the remaining producer.
type Diagnostic struct {
	Severity   string   `json:"severity"` // error|warning
	Code       string   `json:"code"`
	Stage      string   `json:"stage,omitempty"`
	Field      string   `json:"field,omitempty"`
	Message    string   `json:"message"`
	Candidates []string `json:"candidates,omitempty"`
}

// capabilityOptions is the per-capability option whitelist.
var capabilityOptions = map[string]map[string]OptionField{
	CapSubdomain: {
		"sources":         {Kind: "strings", Desc: "passive source names to use"},
		"exclude_sources": {Kind: "strings", Desc: "passive sources to skip"},
		"recursive":       {Kind: "bool", Desc: "recursive enumeration"},
	},
	CapResolve: {
		"types":         {Kind: "strings", Desc: "DNS record types (a/aaaa/cname/ptr/…)"},
		"drop_wildcard": {Kind: "bool", Desc: "drop wildcard-resolved names"},
		"cdn_check":     {Kind: "bool", Desc: "annotate CDN-fronted names"},
	},
	CapGenerate: {},
	CapPortScan: {
		"ports":         {Kind: "string", Desc: "ports expression, e.g. 80,443,8000-8100"},
		"top_ports":     {Kind: "string", Desc: "top-ports shorthand, e.g. 1000"},
		"mode":          {Kind: "string", Desc: "connect|syn"},
		"exclude_hosts": {Kind: "strings", Desc: "hosts to exclude"},
	},
	CapHTTPProbe: {
		"tech_detect":      {Kind: "bool", Desc: "technology detection"},
		"follow_redirects": {Kind: "bool", Desc: "follow redirects (each hop is still guard-checked)"},
		"cdn_detect":       {Kind: "bool", Desc: "CDN detection"},
		"headers":          {Kind: "string_map", Desc: "extra request headers"},
	},
	CapTLSInspect: {
		"mode": {Kind: "string", Desc: "tls probe mode"},
		"sni":  {Kind: "string", Desc: "explicit SNI"},
	},
	CapCrawl: {
		"depth":           {Kind: "int", Desc: "max crawl depth"},
		"rate_limit":      {Kind: "int", Desc: "requests per second"},
		"js_extract":      {Kind: "bool", Desc: "scrape endpoints from JS bodies"},
		"known_files":     {Kind: "string", Desc: "robots|sitemap|all|none"},
		"form_extraction": {Kind: "bool", Desc: "extract form actions as endpoints"},
	},
	CapRuntimeCrawl: {
		"depth":           {Kind: "int", Desc: "max runtime crawl depth"},
		"rate_limit":      {Kind: "int", Desc: "page visits per second"},
		"form_extraction": {Kind: "bool", Desc: "extract rendered form actions as endpoints"},
	},
	CapAPIExtract: {
		"openapi":  {Kind: "bool", Desc: "mine OpenAPI specs"},
		"js":       {Kind: "bool", Desc: "mine JS bundles"},
		"forms":    {Kind: "bool", Desc: "mine HTML forms"},
		"response": {Kind: "bool", Desc: "mine response bodies"},
		"secrets":  {Kind: "bool", Desc: "mine secret candidates"},
		// graphql deliberately excluded: privileged, platform default off.
	},
	CapVulnScan: {
		"tags":       {Kind: "strings", Desc: "nuclei template tags"},
		"severities": {Kind: "strings", Desc: "nuclei severities"},
	},
	CapASNResolve: {},
	CapServiceFP:  {},
	// brute runs on the platform weak-password dictionary and cautious
	// engine presets; the opt-in gate lives in the policy
	// (capability.bruteforce.enabled), not in per-stage options.
	CapBrute: {},
	// takeover/url_history run on adapter defaults; the scope/egress
	// boundary lives in the executor, and public-source budgets are not
	// user-tunable knobs.
	CapTakeover:   {},
	CapURLHistory: {},
	// sensitive_scan runs the per-project rule snapshot; budgets and rules
	// are not per-scan knobs (rules change per project, not per pipeline).
	CapSensitiveScan: {},
}

// OptionSchema returns the overridable option whitelist for a capability.
func OptionSchema(capability string) map[string]OptionField {
	return capabilityOptions[capability]
}

// OptionNames lists the option names for a capability (stable order).
func OptionNames(capability string) []string {
	m := capabilityOptions[capability]
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// ValidateOptions checks that every key is whitelisted for the capability and
// every value matches the declared kind. Unknown keys return candidates for
// self-correction (human typo / corrected retry).
func ValidateOptions(capability string, opts map[string]any) []Diagnostic {
	if len(opts) == 0 {
		return nil
	}
	schema := capabilityOptions[capability]
	var diags []Diagnostic
	for key, val := range opts {
		field, ok := schema[key]
		if !ok {
			diags = append(diags, Diagnostic{
				Severity:   "error",
				Code:       "unknown_option",
				Field:      "options." + key,
				Message:    fmt.Sprintf("option %q is not overridable for capability %q", key, capability),
				Candidates: closest(key, OptionNames(capability)),
			})
			continue
		}
		if !optionKindOK(field.Kind, val) {
			diags = append(diags, Diagnostic{
				Severity: "error",
				Code:     "option_type",
				Field:    "options." + key,
				Message:  fmt.Sprintf("option %q must be %s", key, field.Kind),
			})
		}
	}
	sort.Slice(diags, func(i, j int) bool { return diags[i].Field < diags[j].Field })
	return diags
}

func optionKindOK(kind string, v any) bool {
	switch kind {
	case "string", "int", "number", "bool":
		switch kind {
		case "string":
			_, ok := v.(string)
			return ok
		case "bool":
			_, ok := v.(bool)
			return ok
		case "int":
			f, ok := toFloat(v)
			return ok && f == float64(int64(f))
		case "number":
			_, ok := toFloat(v)
			return ok
		}
		return false
	case "strings":
		items, ok := v.([]any)
		if !ok {
			return false
		}
		for _, it := range items {
			if _, ok := it.(string); !ok {
				return false
			}
		}
		return true
	case "string_map":
		m, ok := v.(map[string]any)
		if !ok {
			return false
		}
		for _, it := range m {
			if _, ok := it.(string); !ok {
				return false
			}
		}
		return true
	}
	return false
}

func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	default:
		return 0, false
	}
}

// ConvertersFor lists registered converters that connect from→to, so a spec
// author (or agent) can be told the valid edge names for a type mismatch.
func ConvertersFor(from, to InputKind) []string {
	out := make([]string, 0, 4)
	for name, c := range converters {
		if c.From == from && c.To == to {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// closest returns candidate names with a shared prefix or small edit distance,
// to make unknown-name diagnostics actionable. Empty when nothing is close.
func closest(name string, candidates []string) []string {
	var out []string
	lower := strings.ToLower(name)
	for _, c := range candidates {
		lc := strings.ToLower(c)
		if strings.HasPrefix(lc, lower) || strings.HasPrefix(lower, lc) || levenshtein(lower, lc) <= 2 {
			out = append(out, c)
		}
	}
	if len(out) > 5 {
		out = out[:5]
	}
	return out
}

func levenshtein(a, b string) int {
	la, lb := len(a), len(b)
	if la == 0 {
		return lb
	}
	if lb == 0 {
		return la
	}
	prev := make([]int, lb+1)
	cur := make([]int, lb+1)
	for j := 0; j <= lb; j++ {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		cur[0] = i
		for j := 1; j <= lb; j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min3(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[lb]
}

func min3(a, b, c int) int {
	if b < a {
		a = b
	}
	if c < a {
		a = c
	}
	return a
}
