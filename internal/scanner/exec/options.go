package exec

import (
	"encoding/json"
	"time"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/scanner/policy"
)

// Query builders translate XLens policy (per-capability ExecutionPolicy +
// strongly typed CapabilityOptions) into capability query structs. This is the
// intra-job mapping; inter-job parallelism (worker slots) lives in the worker
// pool. PD CLI parameters never cross this boundary (architecture §7, §12.1).

// ResolveQuery builds the resolve capability query.
func ResolveQuery(e policy.ExecutionPolicy, o policy.DNSOptions) capability.ResolveQuery {
	q := capability.ResolveQuery{
		Types:        o.Types,
		Resolvers:    o.Resolvers,
		DropWildcard: o.DropWildcard,
		CDNCheck:     o.CDNCheck,
		Concurrency:  e.Concurrency,
		Timeout:      e.Timeout,
	}
	return q
}

// SubdomainQuery builds the subdomain capability query.
func SubdomainQuery(e policy.ExecutionPolicy, o policy.SubdomainOptions) capability.SubdomainQuery {
	return capability.SubdomainQuery{
		Sources: o.Sources,
		Timeout: e.Timeout,
	}
}

// PortQuery builds the port_scan capability query.
func PortQuery(e policy.ExecutionPolicy, o policy.PortOptions) capability.PortScanQuery {
	return capability.PortScanQuery{
		Ports:    o.Ports,
		TopPorts: o.TopPorts,
		Mode:     o.Mode,
		Rate:     e.PPS,
		Timeout:  e.Timeout,
	}
}

// HTTPQuery builds the http_probe capability query.
func HTTPQuery(e policy.ExecutionPolicy, o policy.HTTPOptions) capability.ProbeQuery {
	return capability.ProbeQuery{
		FollowRedirects: o.FollowRedirects,
		TechDetect:      o.TechDetect,
		CDNDetect:       o.CDNDetect,
		Timeout:         e.Timeout,
		Threads:         e.Concurrency,
	}
}

// TLSQuery builds the tls_inspect capability query.
func TLSQuery(e policy.ExecutionPolicy, o policy.TLSOptions) capability.TLSQuery {
	return capability.TLSQuery{
		Mode:        o.Mode,
		SNI:         o.SNI,
		Timeout:     e.Timeout,
		Concurrency: e.Concurrency,
	}
}

// FingerprintQuery builds the service_fingerprint capability query. The
// capability has no per-scan options yet; velocity flows from the execution
// policy.
func FingerprintQuery(e policy.ExecutionPolicy) capability.FingerprintQuery {
	return capability.FingerprintQuery{
		Timeout:     e.Timeout,
		Concurrency: e.Concurrency,
	}
}

// CrawlQuery builds the crawl capability query.
func CrawlQuery(e policy.ExecutionPolicy, o policy.CrawlOptions) capability.CrawlQuery {
	q := capability.CrawlQuery{
		Depth:             o.Depth,
		Timeout:           e.Timeout,
		OutOfScope:        o.OutOfScope,
		KnownFiles:        o.KnownFiles,
		FormExtraction:    o.FormExtraction,
		ScrapeJSResponses: o.JSExtract,
		JSLuice:           o.JSLuice,
		AutomaticFormFill: o.AutomaticFormFill,
		MaxPages:          o.MaxPages,
		MaxResults:        o.MaxResults,
		MaxBodyBytes:      o.MaxBodyBytes,
	}
	if o.RateLimit > 0 {
		q.RateLimit = o.RateLimit
	} else if e.QPS > 0 {
		q.RateLimit = int(e.QPS)
	}
	return q
}

// VulnScanQuery builds the vuln_scan capability query.
func VulnScanQuery(e policy.ExecutionPolicy, o policy.VulnOptions) capability.VulnScanQuery {
	return capability.VulnScanQuery{
		Tags:         o.Tags,
		Severities:   o.Severities,
		TemplateDirs: o.TemplateDirs,
		Timeout:      e.Timeout,
	}
}

// TakeoverQuery builds the takeover capability query. No policy option
// object exists for it (the capability option whitelist is empty); the
// per-request probe timeout is the caller-provided default and the job
// timeout caps the executor client.
func TakeoverQuery(e policy.ExecutionPolicy, base capability.TakeoverQuery) capability.TakeoverQuery {
	q := base
	if q.RequestTimeout <= 0 {
		q.RequestTimeout = 15 * time.Second
	}
	if e.Timeout > 0 && (q.RequestTimeout > e.Timeout || q.RequestTimeout <= 0) {
		q.RequestTimeout = e.Timeout
	}
	return q
}

// URLHistoryQuery builds the url_history capability query. Budgets stay on
// the adapter defaults (public sources are not per-scan tunable knobs);
// IncludeSubdomains comes from the base query built at wiring time.
func URLHistoryQuery(e policy.ExecutionPolicy, base capability.URLHistoryQuery) capability.URLHistoryQuery {
	return base
}

// GeneratorQuery builds the generate capability query. The wordlist no longer
// rides the policy: the dictionary adapter injects the platform
// "subdomain-brute" dictionary at job start. BruteforceOptions stays in the
// signature for call-site stability (its remaining fields are owned by the
// brute-strategy line).
func GeneratorQuery(e policy.ExecutionPolicy, _ policy.BruteforceOptions) capability.GeneratorQuery {
	q := capability.GeneratorQuery{}
	if e.BatchSize > 0 {
		q.Limit = e.BatchSize
	}
	return q
}

// ExtractQuery builds the api_extract capability query (M6 gates).
func ExtractQuery(e policy.ExecutionPolicy, o policy.ExtractOptions) capability.ExtractQuery {
	return capability.ExtractQuery{
		OpenAPI:  o.OpenAPI,
		GraphQL:  o.GraphQL,
		JS:       o.JS,
		Forms:    o.Forms,
		Response: o.Response,
		Secrets:  o.Secrets,
	}
}

// FuzzQuery builds the fuzz capability query. The wordlist is injected by the
// dictionary adapter (platform "web-dir" dictionary); extensions and the
// per-root time/thread caps come from the FuzzOptions when set.
func FuzzQuery(e policy.ExecutionPolicy, o policy.FuzzOptions) capability.FuzzQuery {
	q := capability.FuzzQuery{
		Extensions: o.Extensions,
		Timeout:    e.Timeout,
	}
	if o.Threads > 0 {
		q.Rate = o.Threads
	}
	if o.MaxTimeSec > 0 {
		q.MaxTime = time.Duration(o.MaxTimeSec) * time.Second
	}
	return q
}

// BruteQuery builds the brute capability query. The stage is opt-in: an
// unenabled BruteforceOptions yields an EMPTY query (no velocity defaults).
// The empty base is not the skip mechanism — targets arrive as stage records;
// the executor re-checks the per-scan snapshot (capability.bruteforce.enabled)
// and the adapter's Configured() gate (non-empty weak-password dictionary)
// before running, and the pipeline template marks the stage Optional so an
// unwired executor auto-skips.
func BruteQuery(e policy.ExecutionPolicy, o policy.BruteforceOptions) capability.BruteQuery {
	if !o.Enabled {
		return capability.BruteQuery{}
	}
	return capability.BruteQuery{
		Timeout:   e.Timeout,
		Threads:   e.Concurrency,
		RateLimit: e.QPS,
	}
}

// ---------------------------------------------------------------------------
// Per-scan capability option overlays (audit P0-1)
// ---------------------------------------------------------------------------

// The executors are built once at startup with config-derived base queries.
// Per-scan capability options (policy.override.capability.*) ride the job
// policy snapshot and are overlaid here: non-zero fields win over the base;
// booleans can only be turned on (the base is empty unless config sets it).

func overlaySubdomainOptions(q capability.SubdomainQuery, o policy.SubdomainOptions) capability.SubdomainQuery {
	if len(o.Sources) > 0 {
		q.Sources = o.Sources
	}
	return q
}

func overlayDNSOptions(q capability.ResolveQuery, o policy.DNSOptions) capability.ResolveQuery {
	if len(o.Resolvers) > 0 {
		q.Resolvers = o.Resolvers
	}
	if len(o.Types) > 0 {
		q.Types = o.Types
	}
	if o.DropWildcard {
		q.DropWildcard = true
	}
	if o.CDNCheck {
		q.CDNCheck = true
	}
	return q
}

func overlayPortOptions(q capability.PortScanQuery, o policy.PortOptions) capability.PortScanQuery {
	if o.Ports != "" {
		q.Ports = o.Ports
	}
	if o.TopPorts != "" {
		q.TopPorts = o.TopPorts
	}
	if o.Mode != "" {
		q.Mode = o.Mode
	}
	return q
}

func overlayHTTPOptions(q capability.ProbeQuery, o policy.HTTPOptions) capability.ProbeQuery {
	if o.TechDetect {
		q.TechDetect = true
	}
	if o.FollowRedirects {
		q.FollowRedirects = true
	}
	if o.CDNDetect {
		q.CDNDetect = true
	}
	if o.Proxy != "" {
		q.Proxy = o.Proxy
	}
	if len(o.Headers) > 0 {
		q.Headers = o.Headers
	}
	return q
}

func overlayTLSOptions(q capability.TLSQuery, o policy.TLSOptions) capability.TLSQuery {
	if o.Mode != "" {
		q.Mode = o.Mode
	}
	if o.SNI != "" {
		q.SNI = o.SNI
	}
	return q
}

func overlayCrawlOptions(q capability.CrawlQuery, o policy.CrawlOptions) capability.CrawlQuery {
	if o.Depth > 0 {
		q.Depth = o.Depth
	}
	if o.RateLimit > 0 {
		q.RateLimit = o.RateLimit
	}
	if len(o.OutOfScope) > 0 {
		q.OutOfScope = o.OutOfScope
	}
	if o.KnownFiles != "" {
		q.KnownFiles = o.KnownFiles
	}
	if o.FormExtraction {
		q.FormExtraction = true
	}
	if o.JSExtract {
		q.ScrapeJSResponses = true
	}
	if o.JSLuice {
		q.JSLuice = true
	}
	if o.AutomaticFormFill {
		q.AutomaticFormFill = true
	}
	if o.MaxPages > 0 {
		q.MaxPages = o.MaxPages
	}
	if o.MaxResults > 0 {
		q.MaxResults = o.MaxResults
	}
	if o.MaxBodyBytes > 0 {
		q.MaxBodyBytes = o.MaxBodyBytes
	}
	return q
}

func overlayVulnOptions(q capability.VulnScanQuery, o policy.VulnOptions) capability.VulnScanQuery {
	if len(o.Tags) > 0 {
		q.Tags = o.Tags
	}
	if len(o.Severities) > 0 {
		q.Severities = o.Severities
	}
	if len(o.TemplateDirs) > 0 {
		q.TemplateDirs = o.TemplateDirs
	}
	return q
}

// overlayExtractOptions overlays the stage options snapshot onto the wired
// base query. The typed policy.ExtractOptions cannot distinguish "absent"
// from "explicitly false" (Go's zero value), so an explicit {"secrets":false}
// — what the recon discovery recipes pin on the api stage so sensitive_scan
// owns secret mining and api_extract does not double-mine — had no effect
// while the wired base (policy.DefaultExtract, secrets on) stayed on. The
// raw capability subtree is therefore overlaid a second time, and any
// EXPLICITLY present bool wins over the base in BOTH directions. A snapshot
// without the capability node (atomic capability_run) changes nothing: the
// wired base keeps its defaults.
func overlayExtractOptions(q capability.ExtractQuery, o policy.ExtractOptions, rawCapability json.RawMessage) capability.ExtractQuery {
	if o.OpenAPI {
		q.OpenAPI = true
	}
	if o.GraphQL {
		q.GraphQL = true
	}
	if o.JS {
		q.JS = true
	}
	if o.Forms {
		q.Forms = true
	}
	if o.Response {
		q.Response = true
	}
	if o.Secrets {
		q.Secrets = true
	}
	// Raw presence override: keys explicitly present in the snapshot (true
	// or false) replace the base value. Non-boolean values are ignored —
	// decoding them as presence would misread malformed snapshots.
	if len(rawCapability) > 0 {
		var probe map[string]json.RawMessage
		if err := json.Unmarshal(rawCapability, &probe); err != nil {
			return q
		}
		for key, rawVal := range probe {
			var v bool
			if json.Unmarshal(rawVal, &v) != nil {
				continue
			}
			switch key {
			case "openapi":
				q.OpenAPI = v
			case "graphql":
				q.GraphQL = v
			case "js":
				q.JS = v
			case "forms":
				q.Forms = v
			case "response":
				q.Response = v
			case "secrets":
				q.Secrets = v
			}
		}
	}
	return q
}
