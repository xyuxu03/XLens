package httpx

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
)

func TestCDNOutputHonorsPolicy(t *testing.T) {
	require.Equal(t, "cdn", cdnOutput(true))
	require.Empty(t, cdnOutput(false))
}

func TestApplyCustomCDN(t *testing.T) {
	adapter := (&Adapter{}).SetMatcher(func(ips, cnames []string) (string, bool) {
		for _, ip := range ips {
			if ip == "203.0.113.8" {
				return "Custom Host CDN", true
			}
		}
		for _, name := range cnames {
			if name == "www.cdn.example.net" {
				return "Custom CNAME CDN", true
			}
		}
		return "", false
	})

	// HostIP alone is sufficient; httpx need not also populate A/AAAA.
	byHostIP := capability.ProbeResult{HostIP: "203.0.113.8"}
	adapter.applyCustomCDN(&byHostIP)
	require.True(t, byHostIP.CDN)
	require.Equal(t, "Custom Host CDN", byHostIP.CDNName)

	byCNAME := capability.ProbeResult{CNAMEs: []string{"www.cdn.example.net"}}
	adapter.applyCustomCDN(&byCNAME)
	require.True(t, byCNAME.CDN)
	require.Equal(t, "Custom CNAME CDN", byCNAME.CDNName)

	builtin := capability.ProbeResult{HostIP: "203.0.113.8", CDN: true, CDNName: "Built-in"}
	adapter.applyCustomCDN(&builtin)
	require.Equal(t, "Built-in", builtin.CDNName, "custom rules must not replace httpx provider names")
}
