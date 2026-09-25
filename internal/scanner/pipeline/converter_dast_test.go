package pipeline

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

// crawl_records → vuln_targets keeps only live, de-duplicated URLs (the
// parameterized inputs DAST fuzzing needs).
func TestCrawlRecordsToVulnTargets(t *testing.T) {
	recs := []model.CrawlRecord{
		{URL: "https://a.example.com/login?u=1", StatusCode: 200},
		{URL: "https://a.example.com/item?id=2", StatusCode: 200},
		{URL: "https://a.example.com/login?u=1", StatusCode: 200}, // dup
		{URL: "https://a.example.com/down", StatusCode: 0},        // not live
		{URL: "", StatusCode: 200},                                // empty
	}
	items := make([]json.RawMessage, 0, len(recs))
	for _, r := range recs {
		b, err := json.Marshal(r)
		require.NoError(t, err)
		items = append(items, b)
	}

	got := runConverter[model.VulnTarget](t, "crawl_records_to_vuln_targets", items)
	urls := make([]string, 0, len(got))
	for _, v := range got {
		urls = append(urls, v.Target)
	}
	require.ElementsMatch(t, []string{
		"https://a.example.com/login?u=1",
		"https://a.example.com/item?id=2",
	}, urls)
}
