package reduce

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/cdn"
)

func useTestCDNMatcher(t *testing.T) {
	t.Helper()
	matcher := cdn.NewMatcher([]cdn.Rule{{
		Provider: "Custom CDN", CIDRs: []string{"203.0.113.0/24", "2001:db8::/32"},
		CNAMESuffixes: []string{"cdn.example.net"}, Enabled: true,
	}})
	SetCDNMatcher(matcher.Match)
	t.Cleanup(func() { SetCDNMatcher(nil) })
}

func TestResolveCustomCDN(t *testing.T) {
	useTestCDNMatcher(t)

	for _, result := range []capability.ResolveResult{
		{Name: "a.example.com", IPs: []string{"203.0.113.8"}},
		{Name: "aaaa.example.com", IPs: []string{"2001:db8::8"}},
		{Name: "alias.example.com", CNAME: "www.cdn.example.net"},
	} {
		out := Resolve(result)
		sub := find(out, asset.TypeSubdomain, result.Name)
		require.NotNil(t, sub)
		require.Equal(t, "Custom CDN", sub.Attrs["cdn"])
		require.Contains(t, sub.Relations, asset.FindingRelation{
			Relation: asset.RelProtectedBy,
			Target:   asset.Ref{Type: asset.TypeCDN, Value: "custom cdn"},
		})
	}
}

func TestHTTPCustomCDNAndBuiltInPrecedence(t *testing.T) {
	useTestCDNMatcher(t)

	for _, result := range []capability.ProbeResult{
		{URL: "https://a.example.com", HostIP: "203.0.113.8"},
		{URL: "https://aaaa.example.com", AAAA: []string{"2001:db8::8"}},
		{URL: "https://alias.example.com", CNAMEs: []string{"WWW.CDN.EXAMPLE.NET."}},
	} {
		out := HTTP(result)
		require.NotNil(t, find(out, asset.TypeCDN, "custom cdn"))
		url := find(out, asset.TypeURL, result.URL)
		require.NotNil(t, url)
		require.Equal(t, "Custom CDN", url.Attrs["cdn"])
	}

	builtin := HTTP(capability.ProbeResult{
		URL: "https://builtin.example.com", HostIP: "203.0.113.8", CDN: true, CDNName: "Cloudflare",
	})
	require.NotNil(t, find(builtin, asset.TypeCDN, "cloudflare"))
	require.Nil(t, find(builtin, asset.TypeCDN, "custom cdn"))
}
