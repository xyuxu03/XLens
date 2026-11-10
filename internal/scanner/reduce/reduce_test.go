package reduce

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
)

func find(findings []asset.Finding, t asset.Type, value string) *asset.Finding {
	for i := range findings {
		if findings[i].Type == t && findings[i].Value == value {
			return &findings[i]
		}
	}
	return nil
}

func TestSubdomain(t *testing.T) {
	out := Subdomain(capability.Subdomain{Host: "WWW.Example.COM", Source: "crtsh"})
	require.Len(t, out, 1)
	require.Equal(t, "www.example.com", out[0].Value)
	require.Len(t, out[0].Relations, 1)
	require.Equal(t, asset.RelSubdomainOf, out[0].Relations[0].Relation)
	require.Equal(t, asset.TypeDomain, out[0].Relations[0].Target.Type)
	require.Equal(t, "example.com", out[0].Relations[0].Target.Value)

	require.Empty(t, Subdomain(capability.Subdomain{Host: ""}))
}

func TestResolve(t *testing.T) {
	out := Resolve(capability.ResolveResult{
		Name: "A.Example.COM", IPs: []string{"1.1.1.1", "1.1.1.2"}, CNAME: "cdn.example.net",
		IsCDN: true, CDNName: "Cloudflare",
	})
	sub := find(out, asset.TypeSubdomain, "a.example.com")
	require.NotNil(t, sub)
	require.Len(t, sub.Relations, 4) // 2 ip + cname + cdn
	require.NotNil(t, find(out, asset.TypeIP, "1.1.1.1"))
	require.NotNil(t, find(out, asset.TypeIP, "1.1.1.2"))

	require.Empty(t, Resolve(capability.ResolveResult{}))

	// A name with no answer (NXDOMAIN / empty response) must NOT become an
	// asset: the bruteforce wordlist produces mostly non-existent names.
	require.Empty(t, Resolve(capability.ResolveResult{Name: "nope.example.com"}))
	require.Empty(t, Resolve(capability.ResolveResult{Name: "nope.example.com", IPs: []string{"", "  "}}))

	// A CNAME-only answer is still a real asset.
	cnameOnly := Resolve(capability.ResolveResult{Name: "alias.example.com", CNAME: "target.example.net"})
	require.NotNil(t, find(cnameOnly, asset.TypeSubdomain, "alias.example.com"))
}

func TestPort(t *testing.T) {
	out := Port(capability.PortResult{IP: "1.2.3.4", Port: 443, Proto: "tcp", TLS: true})
	port := find(out, asset.TypePort, "1.2.3.4/443/tcp")
	require.NotNil(t, port)
	require.Len(t, port.Relations, 1)
	require.True(t, port.Relations[0].Reversed, "edge points ip -> port")
	require.NotNil(t, find(out, asset.TypeIP, "1.2.3.4"))

	require.Empty(t, Port(capability.PortResult{}))
}

func TestHTTP(t *testing.T) {
	out := HTTP(capability.ProbeResult{
		URL: "https://a.example.com:443/x", HostIP: "1.2.3.4", Port: "443", Scheme: "https",
		StatusCode: 200, Title: "hello", Technologies: []string{"Nginx", "React"}, CDN: true, CDNName: "Cloudflare",
	})
	url := find(out, asset.TypeURL, "https://a.example.com:443/x")
	require.NotNil(t, url)
	require.NotNil(t, find(out, asset.TypeWebApp, "https://a.example.com"))
	require.NotNil(t, find(out, asset.TypeService, "1.2.3.4/443/https"))
	require.NotNil(t, find(out, asset.TypeTechnology, "nginx"))
	require.NotNil(t, find(out, asset.TypeTechnology, "react"))
	require.NotNil(t, find(out, asset.TypeCDN, "cloudflare"))

	defaultHTTPS := HTTP(capability.ProbeResult{URL: "https://b.example.com/", HostIP: "1.2.3.5"})
	require.NotNil(t, find(defaultHTTPS, asset.TypeService, "1.2.3.5/443/https"))
	defaultHTTP := HTTP(capability.ProbeResult{URL: "http://b.example.com/", HostIP: "1.2.3.5"})
	require.NotNil(t, find(defaultHTTP, asset.TypeService, "1.2.3.5/80/http"))

	require.Empty(t, HTTP(capability.ProbeResult{}))
}

// TestHTTPRedirectAttribution: with follow_redirects on, httpx reports the
// FINAL hop's status/title but keeps URL = the original request. The final
// URL must become the asset (with status/headers/webapp), and the original
// must be recorded as a redirector with a redirects_to edge — never a
// mislabeled "200" on a 301 origin.
func TestHTTPRedirectAttribution(t *testing.T) {
	out := HTTP(capability.ProbeResult{
		URL:          "https://ksyun.com/",
		FinalURL:     "https://www.ksyun.com/",
		HostIP:       "1.2.3.4",
		Port:         "443",
		Scheme:       "https",
		StatusCode:   200,
		Title:        "金山云-全球高品质云服务专家",
		Technologies: []string{"Nginx"},
	})

	// final URL is the real asset, carrying the observed response
	final := find(out, asset.TypeURL, "https://www.ksyun.com/")
	require.NotNil(t, final)
	require.Equal(t, 200, final.Attrs["status_code"])
	require.Equal(t, "金山云-全球高品质云服务专家", final.Attrs["title"])
	require.Equal(t, "https://ksyun.com/", final.Attrs["redirected_from"])

	// Both the final app and the original listener origin remain visible.
	require.NotNil(t, find(out, asset.TypeWebApp, "https://www.ksyun.com"))
	require.NotNil(t, find(out, asset.TypeWebApp, "https://ksyun.com"))

	// redirector is marked + edged, never mislabeled with the final status
	orig := find(out, asset.TypeURL, "https://ksyun.com/")
	require.NotNil(t, orig)
	require.Equal(t, "https://www.ksyun.com/", orig.Attrs["redirect_to"])
	require.Nil(t, orig.Attrs["status_code"])
	require.Contains(t, orig.Relations, asset.FindingRelation{
		Relation: asset.RelRedirectsTo,
		Target:   asset.Ref{Type: asset.TypeURL, Value: "https://www.ksyun.com/"},
	})
}

func TestHTTPDerivesServiceFromARecord(t *testing.T) {
	// httpx often has HostIP empty for hostname probes while A is populated.
	// The service inventory must still be created.
	out := HTTP(capability.ProbeResult{
		URL: "http://a.example.com/", Scheme: "http", Port: "80",
		A: []string{"1.2.3.4"}, StatusCode: 200,
	})
	require.NotNil(t, find(out, asset.TypeService, "1.2.3.4/80/http"))
}

func TestHTTPRedirectPreservesAlternatePort(t *testing.T) {
	out := HTTP(capability.ProbeResult{
		URL: "http://a.example.com:8080/", FinalURL: "https://www.example.com/",
		HostIP: "1.2.3.4", StatusCode: 200,
	})
	origin := find(out, asset.TypeWebApp, "http://a.example.com:8080")
	require.NotNil(t, origin)
	require.Equal(t, "https://www.example.com/", origin.Attrs["redirect_to"])
	require.NotNil(t, find(out, asset.TypeService, "1.2.3.4/8080/http"))
}

func TestHTTPInputPreservesOriginalSchemeAndPort(t *testing.T) {
	out := HTTP(capability.ProbeResult{
		Input: "http://a.example.com", URL: "https://a.example.com", FinalURL: "",
		HostIP: "1.2.3.4", StatusCode: 200,
	})
	origin := find(out, asset.TypeWebApp, "http://a.example.com")
	require.NotNil(t, origin)
	require.Equal(t, "https://a.example.com", origin.Attrs["redirect_to"])
	require.NotNil(t, find(out, asset.TypeURL, "http://a.example.com"))
	require.NotNil(t, find(out, asset.TypeService, "1.2.3.4/80/http"))
}

// TestHTTPRedirectSelfLoop: FinalURL equal to URL (trailing-slash variants
// included) is NOT a redirect — single asset, no redirector, no self-edge.
func TestHTTPRedirectSelfLoop(t *testing.T) {
	out := HTTP(capability.ProbeResult{
		URL: "https://a.example.com/x", FinalURL: "https://a.example.com/x/",
		StatusCode: 200,
	})
	require.NotNil(t, find(out, asset.TypeURL, "https://a.example.com/x"))
	// no redirector asset with redirect_to, and no self-referencing edge
	for _, f := range out {
		if f.Type == asset.TypeURL {
			require.Nil(t, f.Attrs["redirect_to"])
			for _, rel := range f.Relations {
				require.NotEqual(t, asset.RelRedirectsTo, rel.Relation)
			}
		}
	}
}

// TestHTTPResponseHeaders: the recon-intelligence layer surfaces curated
// response headers + auth signals on both the URL and the webapp origin so
// agents can reason about backend/auth without re-probing (P0 of the intel
// shift).
func TestHTTPResponseHeaders(t *testing.T) {
	hdr := map[string]string{
		"Server":                    "nginx/1.24.0",
		"Www-Authenticate":          `Basic realm="admin"`,
		"X-Powered-By":              "Express",
		"Location":                  "/login",
		"Set-Cookie":                "present", // value never persisted
		"Strict-Transport-Security": "max-age=31536000",
	}
	out := HTTP(capability.ProbeResult{
		URL: "https://a.example.com/admin", StatusCode: 401,
		ResponseHeaders: hdr,
	})
	url := find(out, asset.TypeURL, "https://a.example.com/admin")
	require.NotNil(t, url)
	require.Equal(t, hdr, url.Attrs["headers"])
	require.Equal(t, "nginx/1.24.0", url.Attrs["server"])
	require.Equal(t, true, url.Attrs["auth_required"])
	require.Equal(t, "/login", url.Attrs["redirect_to"])
	// Set-Cookie must be the presence flag, never a session value.
	require.Equal(t, "present", url.Attrs["headers"].(map[string]string)["Set-Cookie"])

	wa := find(out, asset.TypeWebApp, "https://a.example.com")
	require.NotNil(t, wa)
	require.Equal(t, hdr, wa.Attrs["headers"])
	require.Equal(t, true, wa.Attrs["auth_required"])

	// 403 also flags auth_required even without a WWW-Authenticate header.
	out2 := HTTP(capability.ProbeResult{URL: "https://b.example.com/x", StatusCode: 403, ResponseHeaders: map[string]string{"Server": "Apache"}})
	url2 := find(out2, asset.TypeURL, "https://b.example.com/x")
	require.Equal(t, true, url2.Attrs["auth_required"])

	// A plain 200 with headers carries headers but no auth flag.
	out3 := HTTP(capability.ProbeResult{URL: "https://c.example.com/", StatusCode: 200, ResponseHeaders: map[string]string{"Server": "Apache"}})
	url3 := find(out3, asset.TypeURL, "https://c.example.com/")
	require.NotContains(t, url3.Attrs, "auth_required")
	require.Equal(t, map[string]string{"Server": "Apache"}, url3.Attrs["headers"])
}

func TestTLS(t *testing.T) {
	fp := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	out := TLS(capability.TLSResult{Host: "a.example.com", FingerprintSHA256: fp, CN: "a.example.com", SANs: []string{"a.example.com"}})
	require.Len(t, out, 1)
	require.Equal(t, asset.TypeCertificate, out[0].Type)
	require.Len(t, out[0].Relations, 1)
	require.Equal(t, asset.RelIssuedFor, out[0].Relations[0].Relation)

	require.Empty(t, TLS(capability.TLSResult{Host: "a.example.com"})) // no fingerprint
}

func TestFingerprint(t *testing.T) {
	out := Fingerprint(capability.FingerprintResult{
		IP: "10.1.2.3", Port: 22, Protocol: "ssh", Transport: "tcp",
		Version: "OpenSSH_8.4", Banner: "SSH-2.0-OpenSSH_8.4p1",
	})
	require.Len(t, out, 1)
	f := out[0]
	require.Equal(t, asset.TypeService, f.Type)
	require.Equal(t, "10.1.2.3/22/ssh", f.Value)
	require.Equal(t, "service_fingerprint", f.Source)
	require.Equal(t, "OpenSSH_8.4", f.Attrs["version"])
	require.Equal(t, "SSH-2.0-OpenSSH_8.4p1", f.Attrs["banner"])
	require.Equal(t, "tcp", f.Attrs["transport"])
	require.Len(t, f.Relations, 1)
	require.True(t, f.Relations[0].Reversed, "edge points ip -> service")

	// TLS services carry the flag.
	out = Fingerprint(capability.FingerprintResult{IP: "10.1.2.3", Port: 636, Protocol: "ldaps", Transport: "tcp", TLS: true})
	require.Len(t, out, 1)
	require.Equal(t, true, out[0].Attrs["tls"])
	require.NotContains(t, out[0].Attrs, "version")

	// HTTP-family results still yield a service asset: http_probe owns the
	// web identity (title/tech), but the service inventory must label the
	// ip/port/scheme even when the fingerprint stage sees the same port.
	for _, proto := range []string{"http", "https", "HTTP"} {
		got := Fingerprint(capability.FingerprintResult{IP: "10.1.2.3", Port: 443, Protocol: proto})
		require.Len(t, got, 1, proto)
		require.Equal(t, asset.TypeService, got[0].Type)
	}
	got := Fingerprint(capability.FingerprintResult{IP: "10.1.2.3", Port: 443, Protocol: "http2", TLS: true})
	require.Len(t, got, 1)
	require.Equal(t, "10.1.2.3/443/https", got[0].Value)
	require.Empty(t, Fingerprint(capability.FingerprintResult{IP: "10.1.2.3", Port: 443, Protocol: ""}))
	require.Empty(t, Fingerprint(capability.FingerprintResult{IP: "10.1.2.3", Port: 0, Protocol: "ssh"}))
}

func TestRegistry(t *testing.T) {
	for _, name := range []string{"subdomain", "resolve", "port_scan", "http_probe", "tls_inspect", "service_fingerprint"} {
		_, ok := For(name)
		require.True(t, ok, name)
	}
	_, ok := For("nope")
	require.False(t, ok)
}
