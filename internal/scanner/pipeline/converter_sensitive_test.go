package pipeline

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

func probeJSON(t *testing.T, recs ...model.ProbeRecord) []json.RawMessage {
	t.Helper()
	out := make([]json.RawMessage, 0, len(recs))
	for _, r := range recs {
		b, err := json.Marshal(r)
		require.NoError(t, err)
		out = append(out, b)
	}
	return out
}

func crawlJSON(t *testing.T, recs ...model.CrawlRecord) []json.RawMessage {
	t.Helper()
	out := make([]json.RawMessage, 0, len(recs))
	for _, r := range recs {
		b, err := json.Marshal(r)
		require.NoError(t, err)
		out = append(out, b)
	}
	return out
}

func decodeProbeTargets(t *testing.T, out []json.RawMessage) []model.ProbeTarget {
	t.Helper()
	var targets []model.ProbeTarget
	require.NoError(t, json.Unmarshal(joinRaw(out), &targets))
	return targets
}

// TestProbeRecordsToSensitiveTargets pins the liveness + media filter:
// only probed-alive URLs (status 1xx-4xx), text-like assets only, deduped.
func TestProbeRecordsToSensitiveTargets(t *testing.T) {
	cv, ok := ConverterByName("probe_records_to_sensitive_targets")
	require.True(t, ok)
	require.Equal(t, InputProbeRecords, cv.From)
	require.Equal(t, InputProbeTargets, cv.To)

	out, err := cv.Fn(probeJSON(t,
		model.ProbeRecord{URL: "https://a.example.com/admin", StatusCode: 200},
		model.ProbeRecord{URL: "https://a.example.com/admin", StatusCode: 200}, // dup
		model.ProbeRecord{URL: "https://a.example.com/logo.png", StatusCode: 200},
		model.ProbeRecord{URL: "https://a.example.com/dead", StatusCode: 0},
		model.ProbeRecord{URL: "https://a.example.com/gone", StatusCode: 502},
		model.ProbeRecord{URL: "https://a.example.com/private", StatusCode: 401},
	))
	require.NoError(t, err)
	require.Equal(t, []model.ProbeTarget{
		{URL: "https://a.example.com/admin"},
		{URL: "https://a.example.com/private"}, // 401 pages still leak secrets
	}, decodeProbeTargets(t, out))
}

// TestCrawlRecordsToSensitiveTargets mirrors the same rules for crawl input.
func TestCrawlRecordsToSensitiveTargets(t *testing.T) {
	cv, ok := ConverterByName("crawl_records_to_sensitive_targets")
	require.True(t, ok)
	require.Equal(t, InputCrawlRecords, cv.From)
	require.Equal(t, InputProbeTargets, cv.To)

	out, err := cv.Fn(crawlJSON(t,
		model.CrawlRecord{URL: "https://a.example.com/page", StatusCode: 200},
		model.CrawlRecord{URL: "https://a.example.com/video.mp4", StatusCode: 200},
		model.CrawlRecord{URL: "https://a.example.com/error", StatusCode: 500},
	))
	require.NoError(t, err)
	require.Equal(t, []model.ProbeTarget{{URL: "https://a.example.com/page"}}, decodeProbeTargets(t, out))
}

// TestSensitiveScanContract pins the registry entry: terminal consumer over
// live probe targets, secret assets, no user-tunable options.
func TestSensitiveScanContract(t *testing.T) {
	ss, ok := Capability(CapSensitiveScan)
	require.True(t, ok)
	require.Equal(t, InputProbeTargets, ss.Contract.Input)
	require.Empty(t, ss.Contract.Output)
	require.Contains(t, ss.Contract.Assets, assetTypeSecret())
	require.Empty(t, OptionSchema(CapSensitiveScan))
	require.Contains(t, ConvertersFor(InputProbeRecords, InputProbeTargets), "probe_records_to_sensitive_targets")
	require.Contains(t, ConvertersFor(InputCrawlRecords, InputProbeTargets), "crawl_records_to_sensitive_targets")
}
