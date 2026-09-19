package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestShardCIDR(t *testing.T) {
	out, ok := shardCIDR("10.0.0.0/24")
	require.True(t, ok)
	require.Equal(t, []string{"10.0.0.0/24"}, out)

	out, ok = shardCIDR("10.0.0.0/8")
	require.True(t, ok)
	require.Len(t, out, 256, "/8 → 256 × /16")
	require.Equal(t, "10.0.0.0/16", out[0])
	require.Equal(t, "10.255.0.0/16", out[len(out)-1])

	out, ok = shardCIDR("10.0.0.0/15")
	require.True(t, ok)
	require.Len(t, out, 2)
	require.Equal(t, []string{"10.0.0.0/16", "10.1.0.0/16"}, out)

	_, ok = shardCIDR("not-a-cidr")
	require.False(t, ok)

	out, ok = shardCIDR("::ffff:10.0.0.0/104")
	require.True(t, ok)
	require.Len(t, out, 256, "4in6 归一化为 10.0.0.0/8 后分片")
	require.Equal(t, "10.0.0.0/16", out[0])
	require.Equal(t, "10.255.0.0/16", out[len(out)-1])

	out, ok = shardCIDR("::ffff:192.168.1.0/120")
	require.True(t, ok)
	require.Equal(t, []string{"192.168.1.0/24"}, out)
}
