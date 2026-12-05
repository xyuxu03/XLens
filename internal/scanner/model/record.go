package model

// Typed records carried by Job.Inputs and exchanged between stages through
// converters. The Job.InputKind determines which record type applies. These
// types are the single source of truth shared by the pipeline registry
// (converters), the scheduler and the adapter executors.

// ResolveName is a DNS name to resolve.
type ResolveName struct {
	Name string `json:"name"`
}

// SubdomainRecord is the output of a subdomain enumeration stage.
type SubdomainRecord struct {
	Host   string `json:"host"`
	Source string `json:"source,omitempty"`
}

// ResolveRecord is the output of a resolve stage.
type ResolveRecord struct {
	Name     string   `json:"name"`
	IPs      []string `json:"ips,omitempty"`
	CNAME    string   `json:"cname,omitempty"`
	Wildcard bool     `json:"wildcard,omitempty"`
}

// PortTarget is a host (ip / cidr / range) to port-scan. Name optionally
// carries the DNS name that resolved to Host, so downstream consumers can
// probe TLS/vhosts with the original name (SNI / Host header) instead of the
// bare IP — probing https://IP:443 without SNI fails on virtually every
// name-vhost deployment and silently drops the site.
type PortTarget struct {
	Host string `json:"host"`
	Name string `json:"name,omitempty"`
}

// IPTarget is a single IP handed to a capability such as ASN resolution.
type IPTarget struct {
	IP string `json:"ip"`
}

// CIDRTarget is a single CIDR prefix (e.g. an ASN prefix or a CIDR shard).
type CIDRTarget struct {
	CIDR string `json:"cidr"`
}

// ASNInfo is the output of an ASN resolution stage.
type ASNInfo struct {
	ASN      uint32   `json:"asn"`
	Org      string   `json:"org,omitempty"`
	Country  string   `json:"country,omitempty"`
	Registry string   `json:"registry,omitempty"`
	Prefixes []string `json:"prefixes,omitempty"`
}

// PortRecord is an observed open port. Host, when set, is the DNS name the
// scan target resolved from; probe/TLS converters prefer it over IP so
// name-based vhosts and TLS SNI survive the port→probe hop.
type PortRecord struct {
	IP    string `json:"ip"`
	Host  string `json:"host,omitempty"`
	Port  int    `json:"port"`
	Proto string `json:"proto,omitempty"`
	TLS   bool   `json:"tls,omitempty"`
}

// ProbeTarget is a URL to HTTP-probe.
type ProbeTarget struct {
	URL string `json:"url"`
}

// ProbeRecord is the output of an http probe stage.
type ProbeRecord struct {
	URL          string   `json:"url"`
	Host         string   `json:"host,omitempty"`
	StatusCode   int      `json:"status_code,omitempty"`
	TLS          bool     `json:"tls,omitempty"`
	Technologies []string `json:"technologies,omitempty"`
}

// TLSHost is a host:port to TLS-inspect.
type TLSHost struct {
	Host string `json:"host"`
	Port int    `json:"port,omitempty"`
}

// TLSRecord is the output of a TLS inspection stage; its SANs feed the
// certificate.SAN → resolve feedback loop (architecture §8.1).
type TLSRecord struct {
	Host        string   `json:"host,omitempty"`
	IP          string   `json:"ip,omitempty"`
	Port        string   `json:"port,omitempty"`
	CN          string   `json:"cn,omitempty"`
	SANs        []string `json:"sans,omitempty"`
	Fingerprint string   `json:"fingerprint,omitempty"`
}

// CrawlRoot is a URL to crawl.
type CrawlRoot struct {
	URL string `json:"url"`
}

// CrawlForm is a parsed HTML form attached to a crawl observation.
type CrawlForm struct {
	Method     string   `json:"method,omitempty"`
	Action     string   `json:"action,omitempty"`
	Enctype    string   `json:"enctype,omitempty"`
	Parameters []string `json:"parameters,omitempty"`
}

// CrawlRecord is a URL observed by the crawler.
type CrawlRecord struct {
	URL        string      `json:"url"`
	Method     string      `json:"method,omitempty"`
	StatusCode int         `json:"status_code,omitempty"`
	Forms      []CrawlForm `json:"forms,omitempty"`
}

// DomainRecord is a subdomain candidate mined from JS/HTML content (the
// XLens equivalent of ARL's WebInfoHunter domain extraction). These records
// are emitted by the api_extract stage and fed back to the resolve stage
// via a feedback edge, growing the asset graph beyond passive sources.
type DomainRecord struct {
	Host string `json:"host"`
	From string `json:"from,omitempty"`
}

// EndpointRecord is one API/endpoint candidate mined by the api_extract
// stage (openapi/graphql/js/form/response). These typed outputs let
// downstream stages and materialization consume endpoint candidates without
// re-parsing the extractor's raw results; the secret_extract and
// domain_extract sinks carry their own record kinds.
type EndpointRecord struct {
	Method     string `json:"method"`
	URL        string `json:"url"`
	Source     string `json:"source,omitempty"`
	Confidence string `json:"confidence,omitempty"`
	From       string `json:"from,omitempty"`
}

// SecretRecord is one mined secret candidate (api_extract secret sink). The
// record mirrors capability.SecretResult so the typed output carries the
// same evidence fields downstream stages and the asset graph consume.
type SecretRecord struct {
	Kind       string `json:"kind"`
	Value      string `json:"value"`
	From       string `json:"from,omitempty"`
	Context    string `json:"context,omitempty"`
	Confidence string `json:"confidence,omitempty"`
	Risk       string `json:"risk,omitempty"`
}

// VulnTarget is a url/host to vulnerability-scan.
type VulnTarget struct {
	Target string `json:"target"`
}

// ArchiveRecord is one archived URL observation produced by the url_history
// stage; archive_records_to_probe_targets feeds it into http_probe for a
// liveness check. Attrs (source/timestamp/status/mime) ride the finding.
type ArchiveRecord struct {
	URL       string `json:"url"` // normalized (dedup key); Original kept for provenance
	Original  string `json:"original,omitempty"`
	Host      string `json:"host,omitempty"`
	Source    string `json:"source,omitempty"`
	Timestamp string `json:"timestamp,omitempty"`
	Status    string `json:"status,omitempty"`
	MimeType  string `json:"mime_type,omitempty"`
}

// FuzzRoot is a live web origin to directory/content-fuzz (one worker pool per
// root). Mirrors CrawlRoot — a bare URL — but kept distinct so the fuzz
// executor's decode is typed and the stage edge is explicit.
type FuzzRoot struct {
	URL string `json:"url"`
}

// ServiceRecord is one identified service produced by the service_fingerprint
// stage. Protocol is the lowercase fingerprintx service name (ssh, mysql,
// postgresql, http, ...). The optional brute stage consumes these records via
// service_records_to_brute_targets.
type ServiceRecord struct {
	IP        string `json:"ip"`
	Port      int    `json:"port"`
	Protocol  string `json:"protocol"`
	Transport string `json:"transport,omitempty"`
	TLS       bool   `json:"tls,omitempty"`
	Version   string `json:"version,omitempty"`
	Banner    string `json:"banner,omitempty"`
}

// BruteTarget is one (host, port, service) tuple the brute stage attacks with
// the weak-password dictionary. Service is the fingerprintx service name the
// brute adapter maps onto the engine's protocol plugin.
type BruteTarget struct {
	Host    string `json:"host"`
	Port    int    `json:"port"`
	Service string `json:"service"`
}
