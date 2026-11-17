package exec

import (
	"context"
	"net/netip"
	"net/url"
	"strings"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/netx"
	"github.com/xyuxu/xlens/internal/scanner/merger"
	"github.com/xyuxu/xlens/internal/scanner/policy"
)

// guard enforces the scan-side egress + scope rules (ADR 0008, audit P0-2):
// IP-literal targets are checked against the resolved egress policy, names
// against the project scope. The enforcement payload rides the job policy
// snapshot, so executors need no store access. A job whose targets are all
// denied becomes a no-op (the queue still completes it normally).
type guard struct {
	egress         *merger.EgressPolicy
	scope          *merger.Scope
	blockedDomains []string
}

// guardOf rebuilds the guard from the snapshot payload. A missing payload
// (older snapshots) falls back to the safe default egress and no scope.
func guardOf(en *policy.Enforcement) guard {
	g := guard{egress: merger.DefaultEgress()}
	if en == nil {
		return g
	}
	g.blockedDomains = append(g.blockedDomains, en.BlockedDomains...)
	e := &merger.EgressPolicy{
		DenyPrivate:  en.Egress.DenyPrivate,
		DenyMetadata: en.Egress.DenyMetadata,
	}
	for _, raw := range en.Egress.AllowCIDRs {
		if p, err := netip.ParsePrefix(raw); err == nil {
			e.AllowCIDRs = append(e.AllowCIDRs, p.Masked())
		}
	}
	for _, raw := range en.Egress.DenyCIDRs {
		if p, err := netip.ParsePrefix(raw); err == nil {
			e.DenyCIDRs = append(e.DenyCIDRs, p.Masked())
		}
	}
	if scope, err := merger.NewScope(en.ScopeDomains, en.ScopeCIDRs); err == nil {
		g.scope = scope
	}
	g.egress = e
	return g
}

// hostAllowed decides whether a scan target may receive traffic:
//   - wildcard names are never allowed (wildcard SAN poisoning, audit P0-3);
//   - IP literals go through the egress policy (deny_private/metadata, CIDR
//     allow/deny lists);
//   - names go through the project scope (empty scope = unrestricted).
//
// The input may be a bare host, host:port, an IPv6 literal or a full URL.
func (g guard) hostAllowed(target string) bool {
	h := target
	if strings.Contains(h, "://") {
		if u, err := url.Parse(h); err == nil && u.Host != "" {
			h = u.Host
		} else {
			return false
		}
	}
	h = scanHost(h)
	if h == "" {
		return false
	}
	if strings.Contains(h, "*") {
		return false
	}
	for _, domain := range g.blockedDomains {
		if h == domain || strings.HasSuffix(h, "."+domain) {
			return false
		}
	}
	if ip, err := netip.ParseAddr(h); err == nil {
		if !g.ipAllowed(ip) {
			return false
		}
		// Scope (audit P0-3): with scope CIDRs configured, a raw IP target must
		// fall inside them. Mirrors merger.Scope semantics: when no CIDRs are
		// configured, IPs derived from in-scope domains stay allowed (otherwise
		// domain-scoped recon could never port-scan its own resolutions).
		if g.scope != nil {
			return g.scope.InScope(asset.TypeIP, ip.String())
		}
		return true
	}
	// CIDR targets (naabu expands them itself): denied when the prefix
	// intersects any denied space — an unexpanded 10.0.0.0/8 must never reach
	// the engine (audit P0-2) — and, under a CIDR scope, must be fully
	// contained in it (audit P0-3).
	if p, err := netip.ParsePrefix(h); err == nil {
		if !g.prefixAllowed(p) {
			return false
		}
		if g.scope != nil {
			return g.scope.ContainsPrefix(p)
		}
		return true
	}
	if g.scope != nil {
		return g.scope.InScope(asset.TypeSubdomain, h)
	}
	return true
}

// ipAllowed applies the scan-side egress rules. Unlike the write-side merger
// (allow-list wins), an explicit deny always wins here — safety first at the
// packet boundary (audit P0-2).
func (g guard) ipAllowed(ip netip.Addr) bool {
	if g.egress == nil {
		return true
	}
	for _, p := range g.egress.DenyCIDRs {
		if p.Contains(ip) {
			return false
		}
	}
	return g.egress.Allowed(ip)
}

// resolvedIPAllowed is the packet-boundary check applied after DNS. Scope
// CIDRs constrain resolved addresses just like literal IP targets; a scope
// containing only domains deliberately leaves derived IPs unrestricted.
func (g guard) resolvedIPAllowed(ip netip.Addr) bool {
	if !g.ipAllowed(ip) {
		return false
	}
	return g.scope == nil || g.scope.InScope(asset.TypeIP, ip.String())
}

// rules adapts the executor's policy to netx without introducing a netx ->
// scanner/merger dependency. The key keeps policy-specific engine pools apart.
func (g guard) rules(upstream string) netx.Rules {
	return netx.Rules{
		AllowHost: g.hostAllowed,
		AllowIP:   g.resolvedIPAllowed,
		Key:       g.key(),
		ProxyURL:  upstream,
	}
}

// ContextWithGuard installs the same resolved-IP policy used by GuardProxy for
// raw TCP adapters and first-party preflight clients whose capability query
// types have no policy field.
func ContextWithGuard(ctx context.Context, enforcement *policy.Enforcement, upstream string) context.Context {
	return netx.WithRules(ctx, guardOf(enforcement).rules(upstream))
}

// prefixAllowed decides a CIDR target: denied when it intersects any deny
// entry (deny-first, as ipAllowed) or — with deny_private/metadata — the
// private/reserved address space; allowed whole only when fully contained in
// one allow entry.
func (g guard) prefixAllowed(p netip.Prefix) bool {
	if g.egress == nil {
		return true
	}
	pm := p.Masked()
	for _, d := range g.egress.DenyCIDRs {
		if pm.Overlaps(d) {
			return false
		}
	}
	for _, a := range g.egress.AllowCIDRs {
		if a.Bits() <= pm.Bits() && a.Contains(pm.Addr()) {
			return true
		}
	}
	if g.egress.DenyMetadata && pm.Overlaps(metadataPrefix) {
		return false
	}
	if g.egress.DenyPrivate {
		for _, n := range privateSpace {
			if pm.Overlaps(n) {
				return false
			}
		}
	}
	return true
}

var (
	metadataPrefix = netip.MustParsePrefix("169.254.169.254/32")
	// privateSpace mirrors netip's private/loopback/link-local/multicast
	// classification as prefixes, so whole-CIDR targets can be checked by
	// intersection.
	privateSpace = []netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/8"),
		netip.MustParsePrefix("172.16.0.0/12"),
		netip.MustParsePrefix("192.168.0.0/16"),
		netip.MustParsePrefix("127.0.0.0/8"),
		netip.MustParsePrefix("169.254.0.0/16"),
		netip.MustParsePrefix("0.0.0.0/8"),
		netip.MustParsePrefix("224.0.0.0/4"),
		netip.MustParsePrefix("fc00::/7"),
		netip.MustParsePrefix("fe80::/10"),
		netip.MustParsePrefix("ff00::/8"),
		netip.MustParsePrefix("::1/128"),
	}
)

// filterHosts drops denied hosts.
func (g guard) filterHosts(hosts []string) []string {
	if len(hosts) == 0 {
		return hosts
	}
	out := hosts[:0]
	for _, h := range hosts {
		if g.hostAllowed(h) {
			out = append(out, h)
		}
	}
	return out
}

// scanHost normalizes a scan target to a bare hostname/IP: trims whitespace
// and the trailing dot, strips the port (bracketed IPv6 aware).
func scanHost(host string) string {
	h := strings.ToLower(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(host), ".")))
	if h == "" {
		return ""
	}
	// [ipv6]:port
	if strings.HasPrefix(h, "[") {
		if end := strings.Index(h, "]"); end > 0 {
			return h[1:end]
		}
		return h
	}
	// host:port — but not bare ipv6
	if i := strings.LastIndex(h, ":"); i > 0 && strings.Count(h, ":") == 1 {
		return h[:i]
	}
	return h
}
