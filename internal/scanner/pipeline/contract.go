// Package pipeline defines the capability registry (strongly typed contracts),
// the converter registry (explicit stage-to-stage edges) and the built-in
// pipeline templates. See ADR 0004 / architecture §5.4.
package pipeline

import "github.com/xyuxu/xlens/internal/core/asset"

// Capability names.
const (
	CapSubdomain  = "subdomain"
	CapResolve    = "resolve"
	CapGenerate   = "generate"
	CapPortScan   = "port_scan"
	CapHTTPProbe  = "http_probe"
	CapTLSInspect = "tls_inspect"
	CapCrawl      = "crawl"
	CapVulnScan   = "vuln_scan"
	CapASNResolve = "asn_resolve"
	CapCIDRExpand = "cidr_expand"
	CapAPIExtract = "api_extract"
	CapOOB        = "oob"
	CapServiceFP  = "service_fingerprint"
	CapFuzz       = "fuzz"

	// Phase 2 reserved capability names (ADR 0006). Registered now so the
	// policy schema does not change when they land.
	CapBruteforce     = "subdomain_bruteforce"
	CapTrafficCapture = "traffic_capture"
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
	CapCIDRExpand: {Name: CapCIDRExpand, Phase: 1, Contract: Contract{
		Input: InputTargets, Output: InputCIDRTargets, Assets: []asset.Type{asset.TypeCIDR, asset.TypeIP}}},
	CapPortScan: {Name: CapPortScan, Phase: 1, Contract: Contract{
		Input: InputPortTargets, Output: InputPortRecords, Assets: []asset.Type{asset.TypePort, asset.TypeService}}},
	CapHTTPProbe: {Name: CapHTTPProbe, Phase: 1, Contract: Contract{
		Input: InputProbeTargets, Output: InputProbeRecords, Assets: []asset.Type{asset.TypeURL, asset.TypeService, asset.TypeTechnology, asset.TypeCDN, asset.TypeWebApp}}},
	CapTLSInspect: {Name: CapTLSInspect, Phase: 1, Contract: Contract{
		Input: InputTLSHosts, Output: InputTLSRecords, Assets: []asset.Type{asset.TypeCertificate}}},
	CapCrawl: {Name: CapCrawl, Phase: 1, Contract: Contract{
		Input: InputCrawlRoots, Output: InputCrawlRecords, Assets: []asset.Type{asset.TypeURL, asset.TypeEndpoint}}},
	CapAPIExtract: {Name: CapAPIExtract, Phase: 1, Contract: Contract{
		Input: InputCrawlRecords, Output: InputDomainRecords, Assets: []asset.Type{asset.TypeEndpoint, asset.TypeSubdomain}}},
	CapVulnScan: {Name: CapVulnScan, Phase: 1, Contract: Contract{
		Input: InputVulnTargets, Output: "", Assets: []asset.Type{asset.TypeVulnerability}}},
	CapServiceFP: {Name: CapServiceFP, Phase: 1, Contract: Contract{
		// Terminal consumer like vuln_scan: identified services reduce
		// straight to findings (ip/port/protocol + version attrs); no stage
		// output records. HTTP-family results are dropped in the reducer —
		// http_probe + wappalyzergo own web identity.
		Input: InputPortRecords, Output: "", Assets: []asset.Type{asset.TypeService}}},
	CapOOB: {Name: CapOOB, Phase: 1, Contract: Contract{
		Input: "", Output: ""}},

	CapBruteforce: {Name: CapBruteforce, Phase: 2, Contract: Contract{
		Input: InputTargets, Output: InputSubdomainRecords, Assets: []asset.Type{asset.TypeSubdomain}}},
	CapTrafficCapture: {Name: CapTrafficCapture, Phase: 2, Contract: Contract{
		Input: InputCrawlRoots, Output: InputCrawlRecords, Assets: []asset.Type{asset.TypeEndpoint, asset.TypeURL}}},
	CapFuzz: {Name: CapFuzz, Phase: 1, Contract: Contract{
		// Terminal consumer: fuzz-discovered paths reduce straight to
		// endpoint/url findings (candidate confidence — unverified beyond
		// a non-error status). No stage output records.
		Input: InputFuzzRoots, Output: "", Assets: []asset.Type{asset.TypeEndpoint, asset.TypeURL}}},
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
