package pipeline

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

func assetTypeVulnerability() asset.Type { return asset.TypeVulnerability }
func assetTypeURL() asset.Type           { return asset.TypeURL }
func assetTypeSecret() asset.Type        { return asset.TypeSecret }

func archiveJSON(t *testing.T, recs ...model.ArchiveRecord) []json.RawMessage {
	t.Helper()
	out := make([]json.RawMessage, 0, len(recs))
	for _, r := range recs {
		b, err := json.Marshal(r)
		require.NoError(t, err)
		out = append(out, b)
	}
	return out
}

// TestArchiveRecordsToProbeTargets verifies the archive → http_probe edge:
// normalized URLs win, empty records are dropped, and duplicates (stage
// batches can overlap across jobs) collapse on the URL.
func TestArchiveRecordsToProbeTargets(t *testing.T) {
	cv, ok := ConverterByName("archive_records_to_probe_targets")
	require.True(t, ok)
	require.Equal(t, InputArchiveRecords, cv.From)
	require.Equal(t, InputProbeTargets, cv.To)

	out, err := cv.Fn(archiveJSON(t,
		model.ArchiveRecord{URL: "http://example.com/", Source: "wayback"},
		model.ArchiveRecord{URL: "http://example.com/", Source: "alienvault-otx"}, // cross-job dup
		model.ArchiveRecord{Original: "http://example.com/only-original", Source: "wayback"},
		model.ArchiveRecord{},
	))
	require.NoError(t, err)
	var targets []model.ProbeTarget
	require.NoError(t, json.Unmarshal(joinRaw(out), &targets))
	require.Equal(t, []model.ProbeTarget{
		{URL: "http://example.com/"},
		{URL: "http://example.com/only-original"},
	}, targets)
}

func joinRaw(items []json.RawMessage) []byte {
	out := []byte{'['}
	for i, it := range items {
		if i > 0 {
			out = append(out, ',')
		}
		out = append(out, it...)
	}
	return append(out, ']')
}

// TestTakeoverAndURLHistoryContracts pins the registry entries: takeover is
// a terminal consumer over resolve records, url_history reads the raw
// target set and emits archive records.
func TestTakeoverAndURLHistoryContracts(t *testing.T) {
	tk, ok := Capability(CapTakeover)
	require.True(t, ok)
	require.Equal(t, InputResolveRecords, tk.Contract.Input)
	require.Empty(t, tk.Contract.Output, "takeover is a terminal consumer")
	require.Contains(t, tk.Contract.Assets, assetTypeVulnerability())

	uh, ok := Capability(CapURLHistory)
	require.True(t, ok)
	require.Equal(t, InputTargets, uh.Contract.Input)
	require.Equal(t, InputArchiveRecords, uh.Contract.Output)
	require.Contains(t, uh.Contract.Assets, assetTypeURL())

	// No user-tunable options: the boundary lives in the executor.
	require.Empty(t, OptionSchema(CapTakeover))
	require.Empty(t, OptionSchema(CapURLHistory))
	// The archive converter connects the new kinds.
	require.Contains(t, ConvertersFor(InputArchiveRecords, InputProbeTargets), "archive_records_to_probe_targets")
}
