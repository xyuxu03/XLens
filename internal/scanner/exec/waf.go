package exec

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/net/proxy"
)

// wafProbeEnabled gates the catch-all probe. It is enabled in production;
// tests and offline environments disable it through SetWAFProbeEnabled so the
// probe never sends real HTTP to fake adapters.
var wafProbeEnabled atomic.Bool

func init() { wafProbeEnabled.Store(true) }

// SetWAFProbeEnabled toggles the WAF catch-all probe. It exists for tests and
// offline environments; production code never calls it.
func SetWAFProbeEnabled(enabled bool) { wafProbeEnabled.Store(enabled) }

// catchAllProbe detects WAF/CDN "catch-all" origins: hosts that return an
// identical response for every path (the iFlySec/Herald "未找到配置" page,
// Cloudflare challenge, generic 404/200 stubs). nuclei CVE/exposure templates
// false-positive en masse on such hosts — on one real target a single
// template hit the same URL ~1280 times, producing 10k+ fake findings.
//
// The probe runs at the start of the vuln_scan stage, per origin: two
// requests to random 16-hex paths. If the status + body length + body prefix
// match, the origin is a catch-all and is dropped from the nuclei target
// list. Aggressive by design (user-opted-in): a real app returning the same
// 200 for /random-1 and /random-2 is almost certainly a stub/WAF page, not a
// vuln target worth scanning.
//
// The probe rides the job's proxy + auth headers so it observes exactly what
// nuclei would observe — no bypass, no blind spot. socks5 proxies are honored
// (the previous version fell back to direct on socks5, leaking the operator's
// real IP past the egress policy — a P0 security fix).

// catchAllOrigin reports whether origin returns an identical response for two
// random paths. origin must be a full URL (scheme://host[:port]). Conservative
// on errors: a network failure returns false (don't drop — let nuclei try).
// Disabled entirely via SetWAFProbeEnabled(false) in tests / offline
// environments where real HTTP would just stall on DNS.
func catchAllOrigin(ctx context.Context, origin, proxyURL string, headers map[string]string, timeout time.Duration) bool {
	if !wafProbeEnabled.Load() {
		return false
	}
	client := newProbeClient(proxyURL, timeout)
	// The probe reads only a body prefix; release the idle keep-alive
	// connection instead of leaving it open for the process lifetime.
	defer client.CloseIdleConnections()
	return probeCatchAll(ctx, client, origin, headers)
}

// newProbeClient builds the HTTP client (and its transport) once per probe
// sweep. Creating a client per origin leaked an idle connection per origin;
// callers own closing it via CloseIdleConnections.
func newProbeClient(proxyURL string, timeout time.Duration) *http.Client {
	client := &http.Client{Timeout: timeout}
	if tr, err := proxyTransport(proxyURL); err == nil {
		client.Transport = tr
	} else {
		// No proxy (or unsupported scheme): still skip TLS verify — the
		// probe only compares response bodies, it does not trust the cert.
		client.Transport = &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}} // #nosec G402
	}
	return client
}

func probeCatchAll(ctx context.Context, client *http.Client, origin string, headers map[string]string) bool {
	p1 := strings.TrimRight(origin, "/") + "/" + randHex(16)
	p2 := strings.TrimRight(origin, "/") + "/" + randHex(16)
	r1, err := fetchSignature(ctx, client, p1, headers)
	if err != nil {
		return false
	}
	r2, err := fetchSignature(ctx, client, p2, headers)
	if err != nil {
		return false
	}
	// Catch-all detection: two random paths return the same status, the
	// same actual body length, and the same first 128 bytes. The first
	// 128 bytes cover the HTML doctype + <head> + <title> — the WAF/stub
	// page's fixed header. The dynamic part (embedded path) appears later
	// in the body, so comparing only the prefix avoids false-negatives on
	// WAF pages that embed the URL while keeping the structural header
	// identical. A real app returns different titles/content for two
	// random paths → different prefix → not catch-all.
	return r1.status == r2.status && r1.bodyLen == r2.bodyLen && r1.head == r2.head
}

type responseSig struct {
	status  int
	bodyLen int    // actual bytes read (not Content-Length header — unreliable)
	head    string // first 128 bytes of body (HTML header/title — fixed on WAF pages)
}

func fetchSignature(ctx context.Context, client *http.Client, u string, headers map[string]string) (responseSig, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return responseSig{}, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; XLensRecon/1.0)")
	resp, err := client.Do(req)
	if err != nil {
		return responseSig{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	// Read up to 4KB: enough for the full HTML head/title (the fixed WAF
	// header) without buffering huge stub pages.
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return responseSig{}, err
	}
	head := string(body)
	if len(head) > 128 {
		head = head[:128]
	}
	return responseSig{status: resp.StatusCode, bodyLen: len(body), head: head}, nil
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// proxyTransport builds an http.Transport routing through proxyURL
// (http://, https://, socks5://). All three are honored so the probe never
// bypasses the configured egress (socks5 was the old leak — it fell back to
// direct, exposing the operator's real IP).
func proxyTransport(proxyURL string) (*http.Transport, error) {
	if proxyURL == "" {
		return nil, errEmptyProxy
	}
	u, err := url.Parse(proxyURL)
	if err != nil {
		return nil, err
	}
	skipVerify := &tls.Config{InsecureSkipVerify: true} // #nosec G402 — the probe only compares response bodies, it does not trust the endpoint
	switch u.Scheme {
	case "http", "https":
		return &http.Transport{Proxy: http.ProxyURL(u), TLSClientConfig: skipVerify}, nil
	case "socks5":
		dialer, derr := proxy.FromURL(u, proxy.Direct)
		if derr != nil {
			return nil, derr
		}
		return &http.Transport{
			DialContext: func(_ context.Context, network, address string) (net.Conn, error) {
				return dialer.Dial(network, address)
			},
			TLSClientConfig: skipVerify,
		}, nil
	default:
		return nil, errUnsupportedScheme
	}
}

var errEmptyProxy = simpleErr("empty proxy URL")
var errUnsupportedScheme = simpleErr("unsupported proxy scheme for catch-all probe (http/https/socks5)")

type simpleErr string

func (e simpleErr) Error() string { return string(e) }
