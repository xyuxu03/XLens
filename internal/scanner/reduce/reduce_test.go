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

	require.Empty(t, HTTP(capability.ProbeResult{}))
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

	// HTTP-family results are dropped: http_probe + wappalyzergo own web
	// identity (no double engines, no racing conclusions).
	for _, proto := range []string{"http", "https", "http2", "HTTP", ""} {
		require.Empty(t, Fingerprint(capability.FingerprintResult{IP: "10.1.2.3", Port: 443, Protocol: proto}), proto)
	}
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
