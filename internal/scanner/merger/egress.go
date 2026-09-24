package merger

import "net/netip"

// EgressPolicy constrains which IPs a scan may touch.
type EgressPolicy struct {
	DenyPrivate  bool
	DenyMetadata bool
	AllowCIDRs   []netip.Prefix
	DenyCIDRs    []netip.Prefix
}

// DefaultEgress returns the default policy. Metadata (169.254.169.254) is
// always denied — it is never a legitimate scan target. Private/loopback space
// is ALLOWED by default: XLens is an authorized-testing platform whose primary
// target is internal/authenticated systems (a scoped private host that the
// operator explicitly declared is intentional, not an accident), and strict
// scope enforcement is the real boundary that keeps packets inside the
// declared targets. Set `egress.deny_private: true` on a project to opt back
// into the private-space safety net.
func DefaultEgress() *EgressPolicy {
	return &EgressPolicy{DenyPrivate: false, DenyMetadata: true}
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
