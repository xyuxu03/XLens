package mapcidr

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestExpand(t *testing.T) {
	a := New()
	ips, err := a.Expand("192.168.1.0/30", 0)
	require.NoError(t, err)
	require.Len(t, ips, 4)

	ips, err = a.Expand("192.168.1.0/24", 10)
	require.NoError(t, err)
	require.Len(t, ips, 10)

	_, err = a.Expand("not-a-cidr", 0)
	require.Error(t, err)
}

func TestCoalesceIPs(t *testing.T) {
	a := New()
	out, err := a.CoalesceIPs([]string{"192.168.1.0", "192.168.1.1"})
	require.NoError(t, err)
	require.Equal(t, []string{"192.168.1.0/31"}, out)

	out, err = a.CoalesceIPs([]string{"192.168.1.1", "192.168.1.2", "192.168.1.3", "192.168.1.4"})
	require.NoError(t, err)
	require.ElementsMatch(t, []string{
		"192.168.1.1/32", "192.168.1.2/31", "192.168.1.4/32",
	}, out)

	out, err = a.CoalesceIPs([]string{"10.0.0.1", "10.0.1.1"})
	require.NoError(t, err)
	require.Len(t, out, 2)

	_, err = a.CoalesceIPs([]string{"bad"})
	require.Error(t, err)
}

func TestRangeToCIDRs(t *testing.T) {
	a := New()
	out, err := a.RangeToCIDRs("10.0.0.0", "10.0.0.255")
	require.NoError(t, err)
	require.Equal(t, []string{"10.0.0.0/24"}, out)

	_, err = a.RangeToCIDRs("bad", "10.0.0.255")
	require.Error(t, err)
}

func TestSubtract(t *testing.T) {
	a := New()

	out, err := a.Subtract(
		[]string{"10.0.0.0/24", "10.0.2.0/24"},
		[]string{"10.0.2.0/24"},
	)
	require.NoError(t, err)
	require.Equal(t, []string{"10.0.0.0/24"}, out)

	out, err = a.Subtract(
		[]string{"10.0.2.0/24"},
		[]string{"10.0.2.0/25"},
	)
	require.NoError(t, err)
	require.Equal(t, []string{"10.0.2.128/25"}, out)

	out, err = a.Subtract(
		[]string{"10.0.0.0/24"},
		[]string{"192.168.0.0/16"},
	)
	require.NoError(t, err)
	require.Equal(t, []string{"10.0.0.0/24"}, out)
}

func TestSplit(t *testing.T) {
	a := New()
	out, err := a.Split("10.0.0.0/24", 4)
	require.NoError(t, err)
	require.Len(t, out, 4)
	require.Equal(t, "10.0.0.0/26", out[0])

	_, err = a.Split("10.0.0.0/24", 0)
	require.Error(t, err)
}

func TestAddressCount(t *testing.T) {
	a := New()
	n, err := a.AddressCount("10.0.0.0/24")
	require.NoError(t, err)
	require.EqualValues(t, 256, n)
}
