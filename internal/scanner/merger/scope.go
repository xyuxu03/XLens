package merger

import (
	"fmt"
	"net/netip"
	"strings"

	"github.com/xyuxu/xlens/internal/core/asset"
)

// Scope is a project whitelist of domains and CIDRs. An empty scope allows
// everything. A scope with only domains allows IPs (they are derived from those
// domains); a scope with only CIDRs allows hostnames (they cannot be evaluated).
type Scope struct {
	domains []string
	cidrs   []netip.Prefix
}

// NewScope builds a Scope from project domains and CIDRs.
func NewScope(domains, cidrs []string) (*Scope, error) {
	s := &Scope{}
	for _, d := range domains {
		d = strings.ToLower(strings.TrimSpace(strings.TrimSuffix(d, ".")))
		if d == "" {
			continue
		}
		s.domains = append(s.domains, d)
	}
	for _, c := range cidrs {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		p, err := netip.ParsePrefix(c)
		if err != nil {
			return nil, fmt.Errorf("scope cidr %q: %w", c, err)
		}
		s.cidrs = append(s.cidrs, p.Masked())
	}
	return s, nil
}

// Empty reports whether the scope restricts nothing.
func (s *Scope) Empty() bool {
	return s == nil || (len(s.domains) == 0 && len(s.cidrs) == 0)
}

// InScope reports whether a finding subject is within scope.
func (s *Scope) InScope(t asset.Type, value string) bool {
	if s.Empty() {
		return true
	}
	switch t {
	case asset.TypeDomain, asset.TypeSubdomain:
		return s.hostInScope(value)
	case asset.TypeIP:
		return s.ipInScope(value)
	case asset.TypeCIDR:
		return s.cidrInScope(value)
	case asset.TypePort:
		host, _, _ := strings.Cut(value, "/")
		return s.ipInScope(host)
	case asset.TypeService:
		host, _, _ := strings.Cut(value, "/")
		return s.ipInScope(host)
	case asset.TypeURL, asset.TypeWebApp:
		host := urlHostname(value)
		if host == "" {
			return true
		}
		if ip, err := netip.ParseAddr(host); err == nil {
			return s.ipInScope(ip.String())
		}
		return s.hostInScope(host)
	case asset.TypeEndpoint:
		_, url, _ := strings.Cut(value, " ")
		host := urlHostname(url)
		if host == "" {
			return true
		}
		if ip, err := netip.ParseAddr(host); err == nil {
			return s.ipInScope(ip.String())
		}
		return s.hostInScope(host)
	}
	// Attributes of in-scope assets (asn/technology/certificate/cdn/waf/vuln).
	return true
}

// Domains returns the configured scope domains (guard-proxy pooling key).
func (s *Scope) Domains() []string {
	if s == nil {
		return nil
	}
	return append([]string(nil), s.domains...)
}

// CIDRs returns the configured scope CIDRs (guard-proxy pooling key).
func (s *Scope) CIDRs() []string {
	if s == nil {
		return nil
	}
	out := make([]string, 0, len(s.cidrs))
	for _, c := range s.cidrs {
		out = append(out, c.String())
	}
	return out
}

func (s *Scope) hostInScope(host string) bool {
	if len(s.domains) == 0 {
		return true
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	for _, d := range s.domains {
		if host == d || strings.HasSuffix(host, "."+d) {
			return true
		}
	}
	return false
}

func (s *Scope) ipInScope(raw string) bool {
	if len(s.cidrs) == 0 {
		return true
	}
	ip, err := netip.ParseAddr(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	ip = ip.Unmap()
	for _, p := range s.cidrs {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

func (s *Scope) cidrInScope(raw string) bool {
	if len(s.cidrs) == 0 {
		return true
	}
	p, err := netip.ParsePrefix(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	return s.ipInScope(p.Addr().String())
}

// ContainsPrefix reports whether a CIDR target is fully within the scope's
// CIDRs. Used by the scan-side guard (audit P0-3): a submitted CIDR that only
// partially overlaps the allowed space must not reach the engine. Mirrors
// ipInScope: no configured CIDRs = unrestricted (IPs derived from in-scope
// domains remain allowed).
func (s *Scope) ContainsPrefix(p netip.Prefix) bool {
	if s == nil || len(s.cidrs) == 0 {
		return true
	}
	pm := p.Masked()
	for _, c := range s.cidrs {
		if c.Bits() <= pm.Bits() && c.Contains(pm.Addr()) {
			return true
		}
	}
	return false
}

func urlHostname(raw string) string {
	raw = strings.TrimSpace(raw)
	if i := strings.Index(raw, "://"); i >= 0 {
		raw = raw[i+3:]
	}
	if i := strings.IndexAny(raw, "/?#"); i >= 0 {
		raw = raw[:i]
	}
	if i := strings.Index(raw, "@"); i >= 0 {
		raw = raw[i+1:]
	}
	if strings.HasPrefix(raw, "[") {
		if i := strings.Index(raw, "]"); i >= 0 {
			return raw[1:i]
		}
	}
	if i := strings.LastIndex(raw, ":"); i >= 0 && !strings.Contains(raw[i+1:], ":") {
		raw = raw[:i]
	}
	return raw
}
