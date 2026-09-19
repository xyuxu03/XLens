package asset

import (
	"fmt"
	"net/netip"
	"strings"
)

type Scope struct {
	Domains []string
	CIDRs   []netip.Prefix
}

func NewScope(domains, cidrs []string) (*Scope, error) {
	s := &Scope{}
	for _, d := range domains {
		v, err := NormalizeFQDN(d)
		if err != nil {
			return nil, fmt.Errorf("bad scope domain %q: %w", d, err)
		}
		s.Domains = append(s.Domains, v)
	}
	for _, c := range cidrs {
		p, err := NormalizeCIDR(c)
		if err != nil {
			return nil, fmt.Errorf("bad scope cidr %q: %w", c, err)
		}
		s.CIDRs = append(s.CIDRs, p)
	}
	return s, nil
}

func (s *Scope) CIDRsString() []string {
	out := make([]string, 0, len(s.CIDRs))
	for _, p := range s.CIDRs {
		out = append(out, p.String())
	}
	return out
}

func (s *Scope) AllowsDomain(name string) bool {
	v, err := NormalizeFQDN(name)
	if err != nil {
		return false
	}
	for _, d := range s.Domains {
		if v == d || strings.HasSuffix(v, "."+d) {
			return true
		}
	}
	return false
}

func (s *Scope) AllowsIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	for _, p := range s.CIDRs {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

func (s *Scope) Allows(typ Type, value string) bool {
	switch typ {
	case TypeDomain, TypeSubdomain:
		return s.AllowsDomain(value)
	case TypeIP:
		ip, ok := ExtractIP(value)
		if !ok {
			return false
		}
		return s.AllowsIP(ip)
	case TypeCIDR:
		p, err := NormalizeCIDR(value)
		if err != nil {
			return false
		}
		for _, sp := range s.CIDRs {
			if sp.Bits() <= p.Bits() && sp.Contains(p.Addr()) {
				return true
			}
		}
		return false
	case TypePort, TypeService:
		ip, ok := ExtractIP(value)
		if !ok {
			return false
		}
		return s.AllowsIP(ip)
	case TypeURL, TypeEndpoint:
		raw := value
		if typ == TypeEndpoint {
			_, rest, ok := strings.Cut(raw, " ")
			if !ok {
				return false
			}
			raw = rest
		}
		host, ok := urlHost(raw)
		if !ok {
			return false
		}
		if ip, err := NormalizeIP(host); err == nil {
			return s.AllowsIP(ip)
		}
		return s.AllowsDomain(host)
	}
	return true
}
