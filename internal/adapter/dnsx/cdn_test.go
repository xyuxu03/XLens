package dnsx

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
)

func TestApplyCustomCDN(t *testing.T) {
	adapter := (&Adapter{}).SetMatcher(func(ips, cnames []string) (string, bool) {
		for _, ip := range ips {
			if ip == "203.0.113.8" {
				return "Custom IP CDN", true
			}
		}
		for _, name := range cnames {
			if name == "www.cdn.example.net" {
				return "Custom CNAME CDN", true
			}
		}
		return "", false
	})

	byIP := capability.ResolveResult{IPs: []string{"203.0.113.8"}}
	adapter.applyCustomCDN(&byIP)
	require.True(t, byIP.IsCDN)
	require.Equal(t, "Custom IP CDN", byIP.CDNName)

	byCNAME := capability.ResolveResult{CNAME: "www.cdn.example.net"}
	adapter.applyCustomCDN(&byCNAME)
	require.True(t, byCNAME.IsCDN)
	require.Equal(t, "Custom CNAME CDN", byCNAME.CDNName)

	builtin := capability.ResolveResult{IPs: []string{"203.0.113.8"}, IsCDN: true, CDNName: "Built-in"}
	adapter.applyCustomCDN(&builtin)
	require.Equal(t, "Built-in", builtin.CDNName, "custom rules must not replace dnsx provider names")

	unnamedBuiltin := capability.ResolveResult{IPs: []string{"203.0.113.8"}, IsCDN: true}
	adapter.applyCustomCDN(&unnamedBuiltin)
	require.Equal(t, "Custom IP CDN", unnamedBuiltin.CDNName)
}
