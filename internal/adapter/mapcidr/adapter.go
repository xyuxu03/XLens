package mapcidr

import (
	"fmt"
	"net"
	"net/netip"

	pdmapcidr "github.com/projectdiscovery/mapcidr"
)

type Adapter struct{}

func New() *Adapter {
	return &Adapter{}
}

func (a *Adapter) Expand(cidr string, limit int) ([]string, error) {
	p, err := netip.ParsePrefix(cidr)
	if err != nil {
		return nil, fmt.Errorf("parse cidr: %w", err)
	}
	stream, err := pdmapcidr.IPAddressesAsStream(p.String())
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, 64)
	for ip := range stream {
		if limit > 0 && len(out) >= limit {
			break
		}
		out = append(out, ip)
	}
	return out, nil
}

func (a *Adapter) CoalesceIPs(ips []string) ([]string, error) {
	var nets []*net.IPNet
	for _, raw := range ips {
		addr, err := netip.ParseAddr(raw)
		if err != nil {
			return nil, fmt.Errorf("parse ip %q: %w", raw, err)
		}
		addr = addr.Unmap()
		bits := 32
		if addr.Is6() {
			bits = 128
		}
		nets = append(nets, ipNetFromPrefix(netip.PrefixFrom(addr, bits)))
	}
	v4, v6 := pdmapcidr.CoalesceCIDRs(nets)
	out := make([]string, 0, len(v4)+len(v6))
	for _, n := range v4 {
		out = append(out, n.String())
	}
	for _, n := range v6 {
		out = append(out, n.String())
	}
	return out, nil
}

func (a *Adapter) RangeToCIDRs(start, end string) ([]string, error) {
	out, err := pdmapcidr.IpRangeToCIDR(start, end)
	if err != nil {
		return nil, fmt.Errorf("ip range to cidr: %w", err)
	}
	return out, nil
}

func (a *Adapter) Subtract(from []string, remove []string) ([]string, error) {
	allow, err := parsePrefixes(from)
	if err != nil {
		return nil, err
	}
	deny, err := parsePrefixes(remove)
	if err != nil {
		return nil, err
	}
	keptAllow := make([]netip.Prefix, 0, len(allow))
	for _, ap := range allow {
		covered := false
		for _, dp := range deny {
			if prefixContains(dp, ap) {
				covered = true
				break
			}
		}
		if !covered {
			keptAllow = append(keptAllow, ap)
		}
	}
	usableDeny := make([]netip.Prefix, 0, len(deny))
	for _, dp := range deny {
		for _, ap := range keptAllow {
			if prefixContains(ap, dp) {
				usableDeny = append(usableDeny, dp)
				break
			}
		}
	}
	if len(usableDeny) == 0 {
		out := make([]string, 0, len(keptAllow))
		for _, p := range keptAllow {
			out = append(out, p.String())
		}
		return out, nil
	}
	allowNets := make([]*net.IPNet, 0, len(keptAllow))
	for _, p := range keptAllow {
		allowNets = append(allowNets, ipNetFromPrefix(p))
	}
	denyNets := make([]*net.IPNet, 0, len(usableDeny))
	for _, p := range usableDeny {
		denyNets = append(denyNets, ipNetFromPrefix(p))
	}
	nets, err := pdmapcidr.RemoveCIDRs(allowNets, denyNets)
	if err != nil {
		return nil, fmt.Errorf("remove cidrs: %w", err)
	}
	out := make([]string, 0, len(nets))
	for _, n := range nets {
		out = append(out, n.String())
	}
	return out, nil
}

func (a *Adapter) Split(cidr string, parts int) ([]string, error) {
	if parts < 1 {
		return nil, fmt.Errorf("parts must be >= 1")
	}
	nets, err := pdmapcidr.SplitN(cidr, parts)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(nets))
	for _, n := range nets {
		out = append(out, n.String())
	}
	return out, nil
}

func (a *Adapter) AddressCount(cidr string) (uint64, error) {
	return pdmapcidr.AddressCount(cidr)
}

func parsePrefixes(cidrs []string) ([]netip.Prefix, error) {
	out := make([]netip.Prefix, 0, len(cidrs))
	for _, raw := range cidrs {
		p, err := netip.ParsePrefix(raw)
		if err != nil {
			return nil, fmt.Errorf("parse cidr %q: %w", raw, err)
		}
		p = netip.PrefixFrom(p.Addr().Unmap(), p.Bits()).Masked()
		out = append(out, p)
	}
	return out, nil
}

func prefixContains(outer, inner netip.Prefix) bool {
	if outer.Bits() > inner.Bits() {
		return false
	}
	if !outer.Contains(inner.Addr()) {
		return false
	}
	return netip.PrefixFrom(inner.Addr(), outer.Bits()).Masked() == outer.Masked()
}

func ipNetFromPrefix(p netip.Prefix) *net.IPNet {
	ip := p.Addr().Unmap()
	if ip.Is6() && !ip.Is4In6() {
		return &net.IPNet{IP: ip.AsSlice(), Mask: net.CIDRMask(p.Bits(), 128)}
	}
	return &net.IPNet{IP: ip.AsSlice(), Mask: net.CIDRMask(p.Bits(), 32)}
}
