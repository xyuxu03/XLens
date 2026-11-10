package naabu

import (
	"context"
	"errors"
	"net"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestResolvePortTargetsUsesSystemResolverAndKeepsNames(t *testing.T) {
	lookup := func(_ context.Context, host string) ([]net.IPAddr, error) {
		switch host {
		case "example.com":
			return []net.IPAddr{{IP: net.ParseIP("192.0.2.1")}, {IP: net.ParseIP("2001:db8::1")}}, nil
		case "nx.example":
			return nil, errors.New("NXDOMAIN")
		default:
			t.Fatalf("unexpected DNS lookup for %q", host)
			return nil, nil
		}
	}
	targets, names := resolvePortTargets(context.Background(), []string{
		"example.com", "example.com", "nx.example", "192.0.2.10",
		"192.0.2.0/24", "192.0.2.1-192.0.2.3",
	}, lookup)
	require.Equal(t, []string{
		"192.0.2.1", "2001:db8::1", "192.0.2.10",
		"192.0.2.0/24", "192.0.2.1-192.0.2.3",
	}, targets)
	require.Equal(t, "example.com", names["192.0.2.1"])
	require.Equal(t, "example.com", names["2001:db8::1"])
	require.NotContains(t, names, "192.0.2.10")
}

func TestResolvePortTargetsSkipsEmptyBatch(t *testing.T) {
	lookup := func(context.Context, string) ([]net.IPAddr, error) {
		return nil, errors.New("NXDOMAIN")
	}
	targets, names := resolvePortTargets(context.Background(), []string{"nx.example"}, lookup)
	require.Empty(t, targets)
	require.Empty(t, names)
}
