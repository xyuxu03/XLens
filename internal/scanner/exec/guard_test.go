package exec

import (
	"context"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/netx"
	"github.com/xyuxu/xlens/internal/scanner/policy"
)

// The scan-side guard (audit P0-2/P0-3): executors filter targets against
// the enforcement payload before dispatching to engines.
func TestGuardScanSide(t *testing.T) {
	permissive := guardOf(&policy.Enforcement{Egress: &policy.EgressRules{}})
	// Explicit private-space deny: the default egress is permissive for
	// private targets (internal/authenticated scanning is the primary use
	// case), so the safety net is exercised by opting in.
	defaultEn := guardOf(&policy.Enforcement{Egress: &policy.EgressRules{DenyPrivate: true, DenyMetadata: true}})
	scoped := guardOf(&policy.Enforcement{
		ScopeDomains: []string{"ksyun.com"},
		Egress:       &policy.EgressRules{},
	})

	// wildcards are never allowed
	require.False(t, permissive.hostAllowed("*.ks3-cn-beijing.ksyun.com"))
	require.False(t, permissive.hostAllowed("ksyun.com.*"))

	// permissive: public + private + loopback + any name
	require.True(t, permissive.hostAllowed("203.0.113.1"))
	require.True(t, permissive.hostAllowed("10.0.0.5"))
	require.True(t, permissive.hostAllowed("127.0.0.1"))
	require.True(t, permissive.hostAllowed("anything.example"))

	// explicit deny_private: private/metadata denied, public allowed, names
	// unrestricted (the safety net, opt-in).
	require.False(t, defaultEn.hostAllowed("10.0.0.5:80"))
	require.False(t, defaultEn.hostAllowed("169.254.169.254"))
	require.True(t, defaultEn.hostAllowed("203.0.113.1:443"))
	require.True(t, defaultEn.hostAllowed("example.com"))

	// scope: names outside the project scope are denied; IP checks stay egress
	require.False(t, scoped.hostAllowed("hnzkclouds.com"))
	require.True(t, scoped.hostAllowed("api.ksyun.com"))
	require.True(t, scoped.hostAllowed("api.ksyun.com:443"))
	require.True(t, scoped.hostAllowed("203.0.113.9"))

	// scope with CIDRs (audit P0-3): raw IP/CIDR targets must fall inside the
	// configured scope CIDRs — a scoped project cannot be pointed at 8.8.8.8.
	cidrScoped := guardOf(&policy.Enforcement{
		ScopeDomains: []string{"ksyun.com"},
		ScopeCIDRs:   []string{"203.0.113.0/24"},
		Egress:       &policy.EgressRules{},
	})
	require.True(t, cidrScoped.hostAllowed("203.0.113.9"))
	require.True(t, cidrScoped.hostAllowed("203.0.113.9:443"))
	require.False(t, cidrScoped.hostAllowed("8.8.8.8"))
	require.True(t, cidrScoped.hostAllowed("203.0.113.0/24"), "fully inside scope")
	require.False(t, cidrScoped.hostAllowed("203.0.113.0/23"), "partially outside scope")
	require.False(t, cidrScoped.hostAllowed("198.51.100.0/24"))
	require.True(t, cidrScoped.hostAllowed("api.ksyun.com"), "domains still checked by name")

	// URL forms and IPv6
	require.True(t, permissive.hostAllowed("http://203.0.113.7:8080/path"))
	require.True(t, permissive.hostAllowed("https://[2001:db8::1]:443/"))
	require.False(t, defaultEn.hostAllowed("http://192.168.1.1/admin"))
	require.False(t, permissive.hostAllowed(""))
	require.False(t, permissive.hostAllowed(":://"))
}

// CIDR allow/deny lists resolve on the guard.
func TestGuardCIDRRules(t *testing.T) {
	g := guardOf(&policy.Enforcement{
		Egress: &policy.EgressRules{
			DenyPrivate: true,
			AllowCIDRs:  []string{"10.2.0.0/16"},
			DenyCIDRs:   []string{"10.2.3.0/24"},
		},
	})
	require.True(t, g.hostAllowed("10.2.1.9"))  // allowed via allow-list
	require.False(t, g.hostAllowed("10.2.3.9")) // denied via deny-list
	require.False(t, g.hostAllowed("10.3.0.9")) // private, not allow-listed
	require.True(t, g.hostAllowed("203.0.113.4"))
}

func TestGuardResolvedIPRulesIncludeEgressScopeAndAllowList(t *testing.T) {
	g := guardOf(&policy.Enforcement{
		ScopeDomains: []string{"example.com"},
		ScopeCIDRs:   []string{"10.2.0.0/16"},
		Egress: &policy.EgressRules{
			DenyPrivate: true,
			AllowCIDRs:  []string{"10.2.0.0/16"},
		},
	})
	rules := g.rules("")
	require.True(t, rules.AllowHost("api.example.com:443"))
	require.True(t, rules.AllowIP(netip.MustParseAddr("10.2.3.4")), "explicit private allow + scope CIDR")
	require.False(t, rules.AllowIP(netip.MustParseAddr("10.3.3.4")), "outside allow-list and private")
	require.False(t, rules.AllowIP(netip.MustParseAddr("203.0.113.4")), "outside scope CIDR")
	ctx := ContextWithGuard(context.Background(), &policy.Enforcement{Egress: &policy.EgressRules{DenyPrivate: true}}, "http://user:pass@proxy.example")
	fromContext, ok := netx.RulesFromContext(ctx)
	require.True(t, ok)
	require.False(t, fromContext.AllowIP(netip.MustParseAddr("127.0.0.1")))
	require.Equal(t, "http://user:pass@proxy.example", fromContext.ProxyURL)
}

func TestGuardScanHost(t *testing.T) {
	require.Equal(t, "example.com", scanHost("Example.COM."))
	require.Equal(t, "10.0.0.1", scanHost("10.0.0.1:443"))
	require.Equal(t, "2001:db8::1", scanHost("[2001:db8::1]:443"))
	require.Equal(t, "2001:db8::1", scanHost("2001:db8::1"))
	require.Equal(t, "", scanHost("  "))
}

// Unexpanded CIDR targets are checked as prefixes (audit P0-2: a bare
// 10.0.0.0/29 must never reach the engine).
func TestGuardCIDRTargets(t *testing.T) {
	// The default egress is permissive for private space (internal scanning is
	// the primary use case); the deny net is opt-in.
	require.True(t, guardOf(nil).hostAllowed("10.0.0.0/29"))

	defaultEn := guardOf(&policy.Enforcement{Egress: &policy.EgressRules{DenyPrivate: true, DenyMetadata: true}})
	require.False(t, defaultEn.hostAllowed("10.0.0.0/29"))
	require.False(t, defaultEn.hostAllowed("10.0.0.0/8"))
	require.False(t, defaultEn.hostAllowed("192.168.0.0/16"))
	require.False(t, defaultEn.hostAllowed("0.0.0.0/0"))
	require.True(t, defaultEn.hostAllowed("203.0.113.0/24"))
	require.True(t, defaultEn.hostAllowed("8.8.8.0/24"))

	// permissive rules let CIDRs through
	permissive := guardOf(&policy.Enforcement{Egress: &policy.EgressRules{}})
	require.True(t, permissive.hostAllowed("10.0.0.0/29"))

	// deny entries intersect the prefix; allow-list requires full containment
	limited := guardOf(&policy.Enforcement{Egress: &policy.EgressRules{
		DenyPrivate: true,
		AllowCIDRs:  []string{"10.2.0.0/16"},
		DenyCIDRs:   []string{"10.2.3.0/24"},
	}})
	require.False(t, limited.hostAllowed("10.2.3.0/26"), "intersects the deny entry")
	require.True(t, limited.hostAllowed("10.2.8.0/24"), "fully inside the allow entry")
	require.False(t, limited.hostAllowed("10.2.0.0/15"), "wider than the allow entry → private denied")
	require.False(t, limited.hostAllowed("10.3.1.0/24"))
}
