package capability

import (
	"context"
	"time"
)

type PortScanQuery struct {
	Targets  []string
	Ports    string
	Mode     string
	Rate     int
	Timeout  time.Duration
	TopPorts string
	// Proxy routes connect-mode TCP through a socks5 outbound proxy (ADR 0008;
	// SYN mode and http proxies are not supported by the engine).
	Proxy string
}

type PortResult struct {
	IP string
	// Host is the optional DNS name the target resolved from (target-set
	// domains scanned by name). Empty when the scan target was a bare IP.
	Host  string
	Port  int
	Proto string
	TLS   bool
	IsCDN bool
}

type PortScanner interface {
	Scan(ctx context.Context, q PortScanQuery, emit func(PortResult) error) error
}

type ProbeQuery struct {
	Targets         []string
	Ports           string
	FollowRedirects bool
	TechDetect      bool
	CDNDetect       bool
	Timeout         time.Duration
	Threads         int
	// Proxy routes HTTP probing through an outbound proxy (ADR 0008).
	Proxy string
	// Headers are extra request headers (incl. Cookie) for authenticated
	// probing of session-protected assets.
	Headers map[string]string
}

type ProbeResult struct {
	Input      string
	URL        string
	Host       string
	HostIP     string
	Scheme     string
	Port       string
	StatusCode int
	Title      string
	// Body is the (bounded) response body used by ARL-compatible
	// fingerprint rules. It is never persisted as-is.
	Body          string
	WebServer     string
	ContentLength int64
	ResponseTime  string
	Technologies  []string
	CDN           bool
	CDNName       string
	CNAMEs        []string
	A             []string
	AAAA          []string
	JarmHash      string
	FavIconHash   string
	// ResponseHeaders carries a curated subset of the HTTP response headers
	// that matter for recon reasoning: Server, Set-Cookie, WWW-Authenticate,
	// Location, X-Powered-By, X-Frame-Options, Content-Security-Policy,
	// Strict-Transport-Security. Agents read these to tell at a glance whether
	// a host needs auth, what backend framework/version it runs, and whether
	// it redirects — without re-probing.
	ResponseHeaders map[string]string
	// FinalURL is the URL after all redirects (httpx -fr). Empty or equal to
	// URL means no redirect happened. When it differs, the response fields
	// above describe the FINAL hop while URL is the original redirector.
	FinalURL string
	TLS      *TLSResult
}

type HTTPProber interface {
	Probe(ctx context.Context, q ProbeQuery, emit func(ProbeResult) error) error
}

// ScreenshotQuery captures one page through the same guard proxy as scans.
// The browser is always the locally installed Chrome; no runtime download.
type ScreenshotQuery struct {
	Target   string
	Proxy    string
	Headers  map[string]string
	Timeout  time.Duration
	Idle     time.Duration
	FullPage bool
}

type Screenshotter interface {
	Screenshot(ctx context.Context, q ScreenshotQuery) ([]byte, error)
	// ScreenshotHTML captures the same page and also returns the rendered
	// HTML, used for browser-side technology fingerprinting.
	ScreenshotHTML(ctx context.Context, q ScreenshotQuery) ([]byte, string, error)
}

// FingerprintQuery asks the service fingerprinter to identify the protocol
// running on already-discovered open ports. Targets are "host:port" strings
// (host is an IP literal; IPv6 uses the bracketed form).
type FingerprintQuery struct {
	Targets     []string
	Timeout     time.Duration
	Concurrency int
	// Proxy is stamped from the scan policy (ADR 0008). The fingerprint
	// engine has no dialer hook: non-empty proxy is honored as a warning and
	// connections go direct (naabu non-socks5 precedent).
	Proxy string
}

// FingerprintResult is one identified service. Protocol is the lowercase
// protocol name (ssh, mysql, redis, ...). HTTP-family protocols flow through
// the http_probe capability instead and are dropped downstream.
type FingerprintResult struct {
	IP        string
	Port      int
	Protocol  string
	Transport string // tcp / udp
	TLS       bool
	Version   string
	Banner    string
}

type ServiceFingerprinter interface {
	Fingerprint(ctx context.Context, q FingerprintQuery, emit func(FingerprintResult) error) error
}

type TLSQuery struct {
	Hosts       []string
	Mode        string
	SNI         string
	Timeout     time.Duration
	Concurrency int
}

type TLSResult struct {
	Host              string
	IP                string
	Port              string
	CN                string
	SANs              []string
	IssuerCN          string
	IssuerDN          string
	NotBefore         time.Time
	NotAfter          time.Time
	FingerprintSHA256 string
	TLSVersion        string
	Cipher            string
	JarmHash          string
	Ja3Hash           string
	SelfSigned        bool
	Expired           bool
	WildcardCert      bool
}

type TLSInspector interface {
	Inspect(ctx context.Context, q TLSQuery, emit func(TLSResult) error) error
}

type ASNRecord struct {
	ASN      uint32
	Org      string
	Country  string
	Registry string
	Prefixes []string
}

type ASNResolver interface {
	ResolveIP(ctx context.Context, ip string) (*ASNRecord, error)
	ResolveASN(ctx context.Context, asn uint32) (*ASNRecord, error)
}

type CrawlQuery struct {
	Root       string
	Depth      int
	RateLimit  int
	Timeout    time.Duration
	OutOfScope []string
	// KnownFiles crawls well-known entry files (robots.txt, sitemap.xml,
	// CTFd-style known files): "", "robots", "sitemap", "all".
	KnownFiles string
	// FormExtraction extracts form/input/textarea/select elements as
	// endpoints (source=form).
	FormExtraction bool
	// ScrapeJSResponses scrapes relative endpoints from JavaScript bodies
	// (source=js). This is katana's -jc pass.
	ScrapeJSResponses bool
	// JSLuice enables katana's jsluice parser (-jsl). It is deeper than the
	// regex pass but memory intensive; callers should gate it behind a
	// standard/deep budget.
	JSLuice bool
	// AutomaticFormFill enables katana's experimental auto form submission
	// (-aff). Off by default: submitting forms mutates the target.
	AutomaticFormFill bool
	// MaxPages caps katana's per-host page count; zero uses the adapter
	// default.
	MaxPages int
	// MaxResults caps emitted crawl records; zero uses the adapter default.
	MaxResults int
	// MaxBodyBytes caps the response body size read by the crawler; zero
	// uses the adapter default.
	MaxBodyBytes int64
	// Proxy routes HTTP traffic through an outbound proxy (ADR 0008).
	Proxy string
	// Headers are extra request headers (incl. Cookie) for authenticated
	// crawling of session-protected assets.
	Headers map[string]string
}

// CrawlForm is a form discovered in a crawled HTML page. Katana already
// parsed it; carrying it through the pipeline avoids a second page fetch and
// preserves input names for endpoint intelligence.
type CrawlForm struct {
	Method     string   `json:"method,omitempty"`
	Action     string   `json:"action,omitempty"`
	Enctype    string   `json:"enctype,omitempty"`
	Parameters []string `json:"parameters,omitempty"`
}

type CrawlResult struct {
	URL          string
	Method       string
	Tag          string
	Source       string
	StatusCode   int
	Technologies []string
	Forms        []CrawlForm
}

type WebCrawler interface {
	Crawl(ctx context.Context, q CrawlQuery, emit func(CrawlResult) error) error
}

type VulnScanQuery struct {
	Targets      []string
	Tags         []string
	Severities   []string
	TemplateDirs []string
	Timeout      time.Duration
	// Proxy routes template HTTP traffic through an outbound proxy (ADR 0008).
	Proxy string
	// Headers are extra request headers (incl. Cookie) applied to every
	// template request for authenticated scanning.
	Headers map[string]string
}

type VulnResult struct {
	TemplateID  string
	Name        string
	Severity    string
	Tags        []string
	Host        string
	MatchedAt   string
	IP          string
	Type        string
	CURLCommand string
	Extracted   []string
	// 漏洞详情（P0：让用户"认识"漏洞，而不是只看到一个 template_id）
	Description string   // 模板的 description 字段
	Reference   []string // 参考链接（CVE/GitHub/厂商公告）
	CVEID       string   // CVE 编号
	CWEID       string   // CWE 编号
	CVSSScore   string   // CVSS 分数
	TemplateURL string   // 模板源码链接（nuclei-templates 仓库）
	MatcherName string   // 命中的匹配器名称
	Request     string   // 完整请求转储（截断）
	Response    string   // 完整响应转储（截断）

	// Optional detail fields for non-nuclei detectors (currently the
	// takeover capability). The nuclei path leaves them empty; the vuln
	// reducer persists them as attrs so users see WHY a takeover was
	// confirmed. Status mirrors the detector's decision ("confirmed").
	Rule       string
	Provider   string
	Confidence string
	Status     string
	Evidence   []string
}

type VulnerabilityScanner interface {
	Scan(ctx context.Context, q VulnScanQuery, emit func(VulnResult) error) error
}
