package reduce

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
)

func TestTakeoverReducerConfirmedBecomesVulnerability(t *testing.T) {
	findings := Takeover(capability.TakeoverResult{
		Status:        "confirmed",
		WildcardState: "verified",
		Finding: &capability.TakeoverFinding{
			Domain:     "lost.example.com",
			CNAME:      "lost-org.github.io",
			Provider:   "github-pages",
			Rule:       "github-pages",
			Severity:   "high",
			Confidence: "high",
			Evidence:   []string{`body contains "There isn't a GitHub Pages site here."`, "status 404"},
			MatchedURL: "https://lost.example.com/",
			StatusCode: 404,
		},
	})
	require.Len(t, findings, 1)
	f := findings[0]
	require.Equal(t, asset.TypeVulnerability, f.Type)
	require.Equal(t, "subdomain-takeover-github-pages@lost.example.com", f.Value)
	require.Equal(t, "takeover", f.Source)
	require.Equal(t, "high", f.Attrs["severity"])
	require.Equal(t, "subdomain-takeover-github-pages", f.Attrs["template_id"])
	require.Equal(t, "subdomain_takeover", f.Attrs["type"])
	require.Equal(t, "subdomain_takeover", f.Attrs["category"])
	require.Equal(t, "github-pages", f.Attrs["provider"])
	require.Equal(t, "github-pages", f.Attrs["rule"])
	require.Equal(t, "high", f.Attrs["confidence"])
	require.Equal(t, "confirmed", f.Attrs["status"])
	require.Equal(t, "lost-org.github.io", f.Attrs["cname"])
	require.Equal(t, "https://lost.example.com/", f.Attrs["matched_url"])
	require.Equal(t, 404, f.Attrs["status_code"])
	require.NotEmpty(t, f.Attrs["evidence"])
	// Reversed has_vuln edge on the affected subdomain (nuclei parity).
	require.Len(t, f.Relations, 1)
	require.Equal(t, asset.RelHasVuln, f.Relations[0].Relation)
	require.True(t, f.Relations[0].Reversed)
	require.Equal(t, asset.TypeSubdomain, f.Relations[0].Target.Type)
	require.Equal(t, "lost.example.com", f.Relations[0].Target.Value)
}

// Non-confirmed results must never become findings: inconclusive means
// probing failed, wildcard_zone means CNAME conclusions are unreliable.
func TestTakeoverReducerSkipsNonConfirmed(t *testing.T) {
	for _, status := range []string{"not_vulnerable", "inconclusive", "wildcard_zone", ""} {
		require.Nil(t, Takeover(capability.TakeoverResult{Status: status}), "status %q", status)
	}
	require.Nil(t, Takeover(capability.TakeoverResult{
		Status:  "confirmed",
		Finding: &capability.TakeoverFinding{Provider: "", Rule: "x"},
	}), "missing provider is not a reportable finding")
}

func TestURLHistoryReducerCarriesArchiveProvenance(t *testing.T) {
	findings := URLHistory(capability.URLHistoryRecord{
		Original:   "http://old.example.com/page?x=1",
		Normalized: "http://old.example.com/page?x=1",
		Host:       "old.example.com",
		Source:     "wayback",
		Timestamp:  "20230115000000",
		Status:     "200",
		MimeType:   "text/html",
	})
	require.Len(t, findings, 1)
	f := findings[0]
	require.Equal(t, asset.TypeURL, f.Type)
	require.Equal(t, "http://old.example.com/page?x=1", f.Value)
	require.Equal(t, "url_history", f.Source)
	require.Equal(t, "url_history", f.Attrs["source"])
	require.Equal(t, "wayback", f.Attrs["archive_source"])
	require.Equal(t, "20230115000000", f.Attrs["timestamp"])
	require.Equal(t, "200", f.Attrs["status"])
	require.Equal(t, "text/html", f.Attrs["mime"])
	require.Len(t, f.Relations, 1)
	require.Equal(t, asset.RelBelongsTo, f.Relations[0].Relation)
}

func TestURLHistoryReducerFallsBackToOriginal(t *testing.T) {
	require.Nil(t, URLHistory(capability.URLHistoryRecord{}))
	findings := URLHistory(capability.URLHistoryRecord{Original: "http://example.com/a"})
	require.Len(t, findings, 1)
	require.Equal(t, "http://example.com/a", findings[0].Value)
}
