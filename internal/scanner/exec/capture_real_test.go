package exec_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/adapter/capture"
	"github.com/xyuxu/xlens/internal/adapter/katana"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/exec"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/policy"
	"github.com/xyuxu/xlens/internal/storage"
)

// TestTrafficCaptureRealKatana is the real-engine probe for the capture
// stage: the actual katana adapter crawls a local origin through the actual
// capture window (no fakes), surfacing the exact error a failing capture job
// reports in production.
func TestTrafficCaptureRealKatana(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "real.db")
	require.NoError(t, storage.Migrate(ctx, dbPath))
	db, err := storage.Connect(ctx, dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	st := storage.NewStore(db)
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: "p1", Name: "real"}))
	require.NoError(t, st.CreateTargetSet(ctx, &model.TargetSet{
		ID: "ts1", ProjectID: "p1", Name: "t", Count: 1, CreatedAt: time.Now(),
	}, nil))
	require.NoError(t, st.CreateScan(ctx, &model.Scan{
		ID: "s1", ProjectID: "p1", TargetSetID: "ts1", Pipeline: "traffic_api",
		Status: model.ScanRunning, CreatedAt: time.Now(),
	}))
	require.NoError(t, st.CreateStage(ctx, &model.Stage{
		ID: "st1", ScanID: "s1", Name: "capture", Capability: "traffic_capture",
		Status: model.StageRunning, CreatedAt: time.Now(),
	}))

	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><body><a href="/page2">next</a></body></html>`))
	}))
	t.Cleanup(origin.Close)

	crw := katana.New(katana.Config{DefaultDepth: 1, Concurrency: 2, Timeout: 20 * time.Second}, nil)
	drv := capture.NewDriver(filepath.Join(t.TempDir(), "ca"), 2, nil)
	e := exec.TrafficCapture(crw, drv, exec.CrawlQuery(policy.ExecutionPolicy{}, policy.CrawlOptions{})).WithOutputs(st)
	job := &model.Job{
		ScanID: "s1", StageID: "st1", Capability: "traffic_capture",
		Inputs: json.RawMessage(`[{"url":"` + origin.URL + `"}]`),
		Policy: json.RawMessage(`{"capability":{"enabled":true},"enforcement":{"egress":{"deny_private":false,"deny_metadata":true,"allow_cidrs":[],"deny_cidrs":[]}}}`),
	}
	err = e.Execute(ctx, job, sqliteMergerEmit(t, st, "traffic_capture"))
	require.NoError(t, err, "capture stage must not error")

	eps, err := st.ListEndpoints(ctx, model.EndpointQuery{ProjectID: "p1"})
	require.NoError(t, err)
	require.NotEmpty(t, eps)
	for _, ep := range eps {
		t.Logf("endpoint: %s %s [%s/%s]", ep.Method, ep.URL, ep.Source, ep.Confidence)
	}
}
