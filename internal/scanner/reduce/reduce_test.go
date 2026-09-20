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

func TestRegistry(t *testing.T) {
	for _, name := range []string{"subdomain", "resolve", "port_scan", "http_probe", "tls_inspect"} {
		_, ok := For(name)
		require.True(t, ok, name)
	}
	_, ok := For("nope")
	require.False(t, ok)
}
