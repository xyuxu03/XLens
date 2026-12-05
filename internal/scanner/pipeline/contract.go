// Package pipeline defines the capability registry (strongly typed contracts),
// the converter registry (explicit stage-to-stage edges) and the built-in
// pipeline templates. See ADR 0004 / architecture §5.4.
package pipeline

import "github.com/xyuxu/xlens/internal/core/asset"

// Capability names.
const (
	CapSubdomain    = "subdomain"
	CapResolve      = "resolve"
	CapGenerate     = "generate"
	CapPortScan     = "port_scan"
	CapHTTPProbe    = "http_probe"
	CapTLSInspect   = "tls_inspect"
	CapCrawl        = "crawl"
	CapRuntimeCrawl = "runtime_crawl"
	CapVulnScan     = "vuln_scan"
	CapASNResolve   = "asn_resolve"
	CapAPIExtract   = "api_extract"
	CapServiceFP    = "service_fingerprint"
	CapFuzz         = "fuzz"
	// CapBrute brute-forces fingerprinted network services with the platform
	// "weak-password" dictionary (praetorian-inc/brutus engine). Terminal
	// consumer: confirmed credential hits reduce straight to secret findings
	// (asset.TypeSecret, masked by the platform viewer policy). Opt-in: the
	// pipeline stage is Optional and the executor only runs when the per-scan
	// policy enables it (capability.bruteforce.enabled) and the dictionary is
	// non-empty.
	CapBrute = "brute"
	// CapTakeover checks CNAME targets of resolved names for unclaimed
	// provider services (terminal consumer: confirmed results reduce to
	// vulnerability findings).
	CapTakeover = "takeover"
	// CapURLHistory collects historical URLs for the ORIGINAL target-set
	// domains from public archives; output records feed http_probe for a
	// liveness check before they can become crawl/vuln targets.
	CapURLHistory = "url_history"
	// CapSensitiveScan fetches LIVE web pages (auth included) and mines
	// secret candidates with the per-project rule engine. Terminal
	// consumer: findings reduce straight to secret assets with the body
	// evidence stored in the shared content blob.
	CapSensitiveScan = "sensitive_scan"
	// CapPageFetch fetches the ORIGINAL target-set URLs (auth included) and
	// records them into the page-watch history. The runner-internal
	// page_watch pipeline is its only producer. Terminal consumer: each
	// fetch reduces to a URL asset observation carrying the watch
	// provenance (watch_id/status/hash/similarity/change_kind); the raw
	// body goes to the shared content blob, never to attrs.
	CapPageFetch = "page_fetch"

	// Phase 2 reserved capability name.
	CapBruteforce = "subdomain_bruteforce"
)

// InputKind names the strongly typed record kind a stage consumes or produces.
type InputKind string

const (
	InputTargets          InputKind = "targets"
	InputResolveNames     InputKind = "resolve_names"
	InputSubdomainRecords InputKind = "subdomain_records"
	InputResolveRecords   InputKind = "resolve_records"
	InputASNTargets       InputKind = "asn_targets"
	InputCIDRTargets      InputKind = "cidr_targets"
	InputPortTargets      InputKind = "port_targets"
	InputPortRecords      InputKind = "port_records"
	InputProbeTargets     InputKind = "probe_targets"
	InputProbeRecords     InputKind = "probe_records"
	InputTLSHosts         InputKind = "tls_hosts"
	InputTLSRecords       InputKind = "tls_records"
	InputCrawlRoots       InputKind = "crawl_roots"
	InputCrawlRecords     InputKind = "crawl_records"
	InputVulnTargets      InputKind = "vuln_targets"
	InputFuzzRoots        InputKind = "fuzz_roots"
	InputDomainRecords    InputKind = "domain_records"
	// InputServiceRecords is one identified service produced by the
	// service_fingerprint stage; service_records_to_brute_targets feeds them
	// into the optional brute stage.
	InputServiceRecords InputKind = "service_records"
	// InputBruteTargets is one (host, port, fingerprintx service) tuple the
	// brute stage attacks with the weak-password dictionary.
	InputBruteTargets InputKind = "brute_targets"
	// InputArchiveRecords is one archived URL observation produced by the
	// url_history stage; archive_records_to_probe_targets feeds them into
	// http_probe for a liveness check.
	InputArchiveRecords InputKind = "archive_records"
)

// Contract is a capability's self-declared typed input/output contract.
type Contract struct {
	Input  InputKind
	Output InputKind // "" means the capability is a terminal consumer
	Assets []asset.Type
}

// CapabilityInfo describes a registered capability.
type CapabilityInfo struct {
	Name     string
	Contract Contract
	Phase    int // 1 = MVP, 2 = Phase 2 (reserved)
}

var capabilities = map[string]CapabilityInfo{
	CapSubdomain: {Name: CapSubdomain, Phase: 1, Contract: Contract{
		Input: InputTargets, Output: InputSubdomainRecords, Assets: []asset.Type{asset.TypeSubdomain}}},
	CapResolve: {Name: CapResolve, Phase: 1, Contract: Contract{
		Input: InputResolveNames, Output: InputResolveRecords, Assets: []asset.Type{asset.TypeIP, asset.TypeSubdomain}}},
	CapGenerate: {Name: CapGenerate, Phase: 1, Contract: Contract{
		Input: InputResolveNames, Output: InputSubdomainRecords, Assets: []asset.Type{asset.TypeSubdomain}}},
	CapASNResolve: {Name: CapASNResolve, Phase: 1, Contract: Contract{
		Input: InputASNTargets, Output: InputCIDRTargets, Assets: []asset.Type{asset.TypeASN, asset.TypeCIDR}}},
	CapPortScan: {Name: CapPortScan, Phase: 1, Contract: Contract{
		Input: InputPortTargets, Output: InputPortRecords, Assets: []asset.Type{asset.TypePort, asset.TypeService}}},
	CapHTTPProbe: {Name: CapHTTPProbe, Phase: 1, Contract: Contract{
		Input: InputProbeTargets, Output: InputProbeRecords, Assets: []asset.Type{asset.TypeURL, asset.TypeService, asset.TypeTechnology, asset.TypeCDN, asset.TypeWebApp}}},
	CapTLSInspect: {Name: CapTLSInspect, Phase: 1, Contract: Contract{
		Input: InputTLSHosts, Output: InputTLSRecords, Assets: []asset.Type{asset.TypeCertificate}}},
	CapCrawl: {Name: CapCrawl, Phase: 1, Contract: Contract{
		Input: InputCrawlRoots, Output: InputCrawlRecords, Assets: []asset.Type{asset.TypeURL, asset.TypeEndpoint}}},
	CapRuntimeCrawl: {Name: CapRuntimeCrawl, Phase: 1, Contract: Contract{
		Input: InputCrawlRoots, Output: InputCrawlRecords, Assets: []asset.Type{asset.TypeURL, asset.TypeEndpoint}}},
	CapAPIExtract: {Name: CapAPIExtract, Phase: 1, Contract: Contract{
		Input: InputCrawlRecords, Output: InputDomainRecords, Assets: []asset.Type{asset.TypeEndpoint, asset.TypeSubdomain}}},
	CapVulnScan: {Name: CapVulnScan, Phase: 1, Contract: Contract{
		Input: InputVulnTargets, Output: "", Assets: []asset.Type{asset.TypeVulnerability}}},
	CapServiceFP: {Name: CapServiceFP, Phase: 1, Contract: Contract{
		// Findings reduce straight to service assets (ip/port/protocol +
		// version attrs). HTTP-family results are dropped in the reducer —
		// http_probe + wappalyzergo own web identity. Identified services
		// are ALSO stage output records (service_records): the optional
		// brute stage consumes them via service_records_to_brute_targets.
		Input: InputPortRecords, Output: InputServiceRecords, Assets: []asset.Type{asset.TypeService}}},
	CapBrute: {Name: CapBrute, Phase: 1, Contract: Contract{
		// Terminal consumer: confirmed weak-password hits reduce straight to
		// credential findings (asset.TypeSecret). The stage is Optional —
		// when no executor is wired the scheduler auto-skips it.
		Input: InputBruteTargets, Output: "", Assets: []asset.Type{asset.TypeSecret}}},
	CapBruteforce: {Name: CapBruteforce, Phase: 2, Contract: Contract{
		Input: InputTargets, Output: InputSubdomainRecords, Assets: []asset.Type{asset.TypeSubdomain}}},
	CapFuzz: {Name: CapFuzz, Phase: 1, Contract: Contract{
		// Terminal consumer: fuzz-discovered paths reduce straight to
		// endpoint/url findings (candidate confidence — unverified beyond
		// a non-error status). No stage output records.
		Input: InputFuzzRoots, Output: "", Assets: []asset.Type{asset.TypeEndpoint, asset.TypeURL}}},
	CapTakeover: {Name: CapTakeover, Phase: 1, Contract: Contract{
		// Terminal consumer over resolve records (CNAME + wildcard flags
		// ride along): confirmed takeovers reduce straight to
		// vulnerability findings; inconclusive/not-vulnerable/wildcard
		// results are never reported.
		Input: InputResolveRecords, Output: "", Assets: []asset.Type{asset.TypeVulnerability}}},
	CapURLHistory: {Name: CapURLHistory, Phase: 1, Contract: Contract{
		// Reads the ORIGINAL target set only (never brute/resolved
		// subdomains — one archive query per original target). Archived
		// URLs are stage records consumed by http_probe via
		// archive_records_to_probe_targets; only probed-live URLs may
		// become crawl/vuln targets downstream.
		Input: InputTargets, Output: InputArchiveRecords, Assets: []asset.Type{asset.TypeURL}}},
	CapSensitiveScan: {Name: CapSensitiveScan, Phase: 1, Contract: Contract{
		// Terminal consumer over LIVE URLs only (probe survivors and
		// crawl records with a response): secret candidates reduce
		// straight to secret assets; the page body rides the finding as
		// content evidence for the shared blob store.
		Input: InputProbeTargets, Output: "", Assets: []asset.Type{asset.TypeSecret}}},
	CapPageFetch: {Name: CapPageFetch, Phase: 1, Contract: Contract{
		// Terminal consumer over the ORIGINAL target set URLs: each fetch
		// reduces straight to a URL asset observation with the page-watch
		// provenance; the pagefetch adapter rejects non-text bodies so a
		// binary page fails visibly instead of masquerading as unchanged.
		Input: InputTargets, Output: "", Assets: []asset.Type{asset.TypeURL}}},
}

// Capability returns the registered capability, or false.
func Capability(name string) (CapabilityInfo, bool) {
	c, ok := capabilities[name]
	return c, ok
}

// CapabilityNames lists all registered capability names (any phase).
func CapabilityNames() []string {
	out := make([]string, 0, len(capabilities))
	for name := range capabilities {
		out = append(out, name)
	}
	return out
}
