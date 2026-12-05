package pipeline

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

// TestAPIExtractTemplate pins the fixed single-capability collection pipeline:
// explicit target-set URLs enter api_extract through a normal registered
// converter, and the stage snapshot pins the legacy secret sink off.
func TestAPIExtractTemplate(t *testing.T) {
	tmpl, ok := TemplateByName("api_extract")
	require.True(t, ok, "api_extract is a built-in fixed pipeline")
	require.NoError(t, ValidateTemplate(tmpl))
	require.Len(t, tmpl.Stages, 1)

	st := tmpl.Stages[0]
	require.Equal(t, CapAPIExtract, st.Capability)
	require.Len(t, st.Inputs, 1)
	require.Equal(t, TargetSetSource, st.Inputs[0].From)
	require.Equal(t, "targets_to_crawl_records", st.Inputs[0].Convert)
	require.Equal(t, false, st.Options["secrets"], "sensitive_scan owns secret mining")

	cv, ok := ConverterByName(st.Inputs[0].Convert)
	require.True(t, ok)
	require.Equal(t, InputTargets, cv.From)
	require.Equal(t, InputCrawlRecords, cv.To)
}

func TestTargetsToCrawlRecordsPreservesExplicitURLs(t *testing.T) {
	in := []json.RawMessage{
		encode(t, model.Target{Type: model.TargetURL, Value: "https://app.example.test/static/app.js?ver=1"}),
		encode(t, model.Target{Type: model.TargetURL, Value: "https://app.example.test/static/app.js?ver=2"}),
		encode(t, model.Target{Type: model.TargetDomain, Value: "example.test"}),
		encode(t, model.Target{Type: model.TargetURL, Value: ""}),
	}
	got := runConverter[model.CrawlRecord](t, "targets_to_crawl_records", in)
	require.Equal(t, []model.CrawlRecord{
		{URL: "https://app.example.test/static/app.js?ver=1", Method: "GET"},
		{URL: "https://app.example.test/static/app.js?ver=2", Method: "GET"},
	}, got, "explicit path/query survive; domains are never expanded into roots")
}

func TestAPIExtractStageRecordCarriesNoBody(t *testing.T) {
	// The converter's output is a CrawlRecord, not document evidence. The raw
	// JS body is fetched later by the existing api_extract executor and enters
	// the sink/reducer path content-addressed.
	raw, err := json.Marshal(model.CrawlRecord{URL: "https://app.example.test/app.js", Method: "GET"})
	require.NoError(t, err)
	require.NotContains(t, string(raw), "body")
}
