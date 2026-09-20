package merger

import "net/netip"

// EgressPolicy constrains which IPs a scan may touch. The default denies
// private, loopback, link-local, multicast and unspecified addresses (which
// also covers cloud metadata such as 169.254.169.254).
type EgressPolicy struct {
	DenyPrivate  bool
	DenyMetadata bool
	AllowCIDRs   []netip.Prefix
	DenyCIDRs    []netip.Prefix
}

// DefaultEgress returns the safe default policy.
func DefaultEgress() *EgressPolicy {
	return &EgressPolicy{DenyPrivate: true, DenyMetadata: true}
}

var metadataAddr = netip.MustParseAddr("169.254.169.254")

// Allowed reports whether egress to ip is permitted.
func (e *EgressPolicy) Allowed(ip netip.Addr) bool {
	if e == nil {
		return true
	}
	if !ip.IsValid() {
		return true
	}
	ip = ip.Unmap()
	for _, p := range e.AllowCIDRs {
		if p.Contains(ip) {
			return true
		}
	}
	for _, p := range e.DenyCIDRs {
		if p.Contains(ip) {
			return false
		}
	}
	if e.DenyMetadata && ip == metadataAddr {
		return false
	}
	if e.DenyPrivate {
		if ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() ||
			ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
			return false
		}
	}
	return true
}
