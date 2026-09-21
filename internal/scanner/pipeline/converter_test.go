package pipeline

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

// Wildcard SAN entries (*.example.com) are sanitized to the parent domain so
// resolve jobs never receive idna-invalid names (audit P0-3).
func TestTLSRecordsToResolveNamesWildcard(t *testing.T) {
	raw := func(v any) []json.RawMessage {
		b, err := json.Marshal(v)
		require.NoError(t, err)
		return []json.RawMessage{json.RawMessage(string(b))}
	}
	out, err := tlsRecordsToResolveNames(raw(model.TLSRecord{
		Host: "ks3-cn-beijing.ksyun.com",
		CN:   "*.ks3-cn-beijing.ksyun.com",
		SANs: []string{"*.ks3-cn-beijing.ksyun.com", "api.ksyun.com", "*.EXAMPLE.NET."},
	}))
	require.NoError(t, err)
	require.Len(t, out, 3)
	var names []string
	for _, r := range out {
		var n model.ResolveName
		require.NoError(t, json.Unmarshal(r, &n))
		names = append(names, n.Name)
	}
	require.Equal(t, "ks3-cn-beijing.ksyun.com", names[0], "wildcard SAN resolves the parent domain")
	require.Equal(t, "api.ksyun.com", names[1])
	require.Equal(t, "example.net", names[2], "trailing dot and case normalized; wildcard stripped")
}
