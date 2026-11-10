package exec

import (
	"strings"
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

// GeneratorQuery builds the generate capability query.
func GeneratorQuery(e policy.ExecutionPolicy, o policy.BruteforceOptions) capability.GeneratorQuery {
	q := capability.GeneratorQuery{}
	if o.Wordlist != "" {
		q.Words = splitComma(o.Wordlist)
	}
	if e.BatchSize > 0 {
		q.Limit = e.BatchSize
	}
	return q
}

// overlayGeneratorOptions applies per-scan bruteforce options (job snapshot):
// a non-empty override wordlist wins over the platform base.
func overlayGeneratorOptions(q capability.GeneratorQuery, o policy.BruteforceOptions) capability.GeneratorQuery {
	if o.Wordlist != "" {
		q.Words = splitComma(o.Wordlist)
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

// FuzzQuery builds the fuzz capability query. The wordlist is a file path
// (the adapter handles the embedded-default fallback); threads and max-time
// come from the FuzzOptions when set.
func FuzzQuery(e policy.ExecutionPolicy, o policy.FuzzOptions) capability.FuzzQuery {
	q := capability.FuzzQuery{
		Wordlist:   o.Wordlist,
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

func splitComma(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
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

func overlayExtractOptions(q capability.ExtractQuery, o policy.ExtractOptions) capability.ExtractQuery {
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
	return q
}
