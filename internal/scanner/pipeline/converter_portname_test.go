package pipeline

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

func rawOne(t *testing.T, v any) []json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return []json.RawMessage{json.RawMessage(string(b))}
}

// resolveRecordsToPortTargets must carry the resolved DNS name alongside the
// IP so downstream probe/TLS stages can use SNI/Host headers.
func TestResolveRecordsToPortTargetsCarriesName(t *testing.T) {
	out, err := resolveRecordsToPortTargets(rawOne(t, model.ResolveRecord{
		Name: "1win.com",
		IPs:  []string{"194.67.193.1", "194.67.193.2"},
	}))
	require.NoError(t, err)
	require.Len(t, out, 2)
	for _, r := range out {
		var pt model.PortTarget
		require.NoError(t, json.Unmarshal(r, &pt))
		require.Equal(t, "1win.com", pt.Name, "name survives the resolve→port hop")
		require.NotEmpty(t, pt.Host)
	}
}

// portRecordsToProbeTargets must prefer the DNS name over the bare IP:
// https://IP:443 without SNI fails on name-vhost deployments.
func TestPortRecordsToProbeTargetsPrefersHost(t *testing.T) {
	out, err := portRecordsToProbeTargets(rawOne(t, model.PortRecord{
		IP:   "194.67.193.1",
		Host: "1win.com",
		Port: 443,
	}))
	require.NoError(t, err)
	require.Len(t, out, 1)
	var pt model.ProbeTarget
	require.NoError(t, json.Unmarshal(out[0], &pt))
	require.Equal(t, "https://1win.com", pt.URL, "probe URL uses the DNS name, not the IP")

	// Fallback: no Host → bare IP (unchanged legacy behavior).
	out, err = portRecordsToProbeTargets(rawOne(t, model.PortRecord{IP: "1.2.3.4", Port: 8080}))
	require.NoError(t, err)
	require.Len(t, out, 1)
	require.NoError(t, json.Unmarshal(out[0], &pt))
	require.Equal(t, "http://1.2.3.4:8080", pt.URL)
}

// portRecordsToTLSHosts must prefer the DNS name so the TLS handshake gets a
// SNI the server actually serves a certificate for.
func TestPortRecordsToTLSHostsPrefersHost(t *testing.T) {
	out, err := portRecordsToTLSHosts(rawOne(t, model.PortRecord{
		IP:   "194.67.193.1",
		Host: "1win.com",
		Port: 443,
	}))
	require.NoError(t, err)
	require.Len(t, out, 1)
	var h model.TLSHost
	require.NoError(t, json.Unmarshal(out[0], &h))
	require.Equal(t, "1win.com", h.Host, "TLS host uses the DNS name for SNI")
	require.Equal(t, 443, h.Port)
}
