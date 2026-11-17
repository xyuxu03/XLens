package tlsx

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/netx"
)

func TestValidateTLSAddressChecksResolvedIPAndExplicitAllow(t *testing.T) {
	rules := netx.Rules{
		AllowHost: func(string) bool { return true },
		AllowIP:   func(ip netip.Addr) bool { return !ip.IsLoopback() && !ip.IsPrivate() },
	}
	require.ErrorIs(t, validateTLSAddress(rules, "rebind.test", "127.0.0.1", "443"), netx.DestinationDenied)
	require.ErrorIs(t, validateTLSAddress(rules, "rebind.test", "10.0.0.1", "443"), netx.DestinationDenied)
	require.NoError(t, validateTLSAddress(rules, "public.test", "192.0.2.1", "443"))

	rules.AllowIP = func(ip netip.Addr) bool { return ip.IsLoopback() }
	require.NoError(t, validateTLSAddress(rules, "internal.test", "127.0.0.1", "443"))
}
