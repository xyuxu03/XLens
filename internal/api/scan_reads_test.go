package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service/scan"
)

func TestViewerEventWindowMasksSecretWithoutMutatingSource(t *testing.T) {
	source := map[string]any{"asset_type": "secret", "value": "AKID1234567890abcd"}
	window := &scan.EventWindow{Items: []scan.EventWindowItem{{
		Seq: "9101", ScanID: "scan_demo", Type: "asset_discovered",
		CreatedAt: time.Now(), Payload: source,
	}}}

	masked := viewerEventWindow(window)
	require.Equal(t, "AKID…‹masked›…cd", masked.Items[0].Payload["value"])
	require.Equal(t, "AKID1234567890abcd", source["value"], "the source payload must not be mutated (shared cache)")

	// Non-secret events pass through unchanged.
	plain := viewerEventWindow(&scan.EventWindow{Items: []scan.EventWindowItem{{
		Seq: "1", Type: "progress", Payload: map[string]any{"done": float64(3)},
	}}})
	require.Equal(t, float64(3), plain.Items[0].Payload["done"])
	require.Nil(t, viewerEventWindow(nil))
}

func TestViewerScanDetailSummaryRedactsStagePolicy(t *testing.T) {
	source := &scan.ScanDetailSummary{
		Scan:   &scan.ScanSummaryHeader{ID: "scan_demo"},
		Stages: []*model.Stage{{ID: "st", Policy: []byte(`{"secret":"SENTINEL","name":"resolve"}`)}},
	}
	out := viewerScanDetailSummary(source)
	require.NotContains(t, string(out.Stages[0].Policy), "SENTINEL")
	require.Contains(t, string(out.Stages[0].Policy), "******")
	require.Contains(t, string(source.Stages[0].Policy), "SENTINEL", "the stored snapshot is never modified")
	require.Equal(t, "scan_demo", out.Scan.ID)
	require.Nil(t, viewerScanDetailSummary(nil))
}

func TestScanEventsWindowRejectsBothCursors(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := &Router{}
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/v1/scans/x/events/window?before=10&after=5", nil)
	ctx.Params = gin.Params{{Key: "id", Value: "x"}}
	router.scanEventsWindow(ctx)
	require.Equal(t, http.StatusBadRequest, recorder.Code)
	require.Contains(t, recorder.Body.String(), "mutually exclusive")
}

func TestScanEventsWindowRejectsInvalidLimit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := &Router{}
	for _, target := range []string{"/?limit=0", "/?limit=1001", "/?before=not-a-number", "/?after=-1"} {
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		ctx.Request = httptest.NewRequest(http.MethodGet, "/api/v1/scans/x/events/window"+target, nil)
		ctx.Params = gin.Params{{Key: "id", Value: "x"}}
		router.scanEventsWindow(ctx)
		require.Equal(t, http.StatusBadRequest, recorder.Code, target)
	}
}
