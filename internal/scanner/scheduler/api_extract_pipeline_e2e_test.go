package scheduler_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/adapter/apiextract"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/cancel"
	"github.com/xyuxu/xlens/internal/scanner/count"
	"github.com/xyuxu/xlens/internal/scanner/exec"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/planner"
	"github.com/xyuxu/xlens/internal/scanner/policy"
	"github.com/xyuxu/xlens/internal/scanner/queue"
	"github.com/xyuxu/xlens/internal/scanner/scheduler"
	"github.com/xyuxu/xlens/internal/scanner/worker"
	"github.com/xyuxu/xlens/internal/service/contract"
	scansvc "github.com/xyuxu/xlens/internal/service/scan"
	"github.com/xyuxu/xlens/internal/service/servicetest"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// TestAPIExtractPipelineEndToEnd drives the product-fixed api_extract pipeline
// from ScanService → planner → converter → scheduler → executor. The explicit
// URL target reaches the extractor as a CrawlRecord, the JS document and endpoint
// ride the existing sink/reducer/merger chain, and secrets=false keeps secret
// mining owned by sensitive_scan.
func TestAPIExtractPipelineEndToEnd(t *testing.T) {
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/javascript")
		_, _ = w.Write([]byte(`fetch("/api/items"); const token="AKIAIOSFODNN7EXAMPLE";`))
	}))
	t.Cleanup(fixture.Close)

	store := storagetest.Open(t)
	ctx := context.Background()
	require.NoError(t, store.CreateProject(ctx, &asset.Project{ID: "p1", Name: "fixed-api", CreatedAt: time.Now()}))
	q := queue.New(store)
	sch := scheduler.New(store, q, scheduler.Config{PollInterval: 10 * time.Millisecond}, servicetest.QuietLog())
	scans := scansvc.NewScanService(store, store, store, planner.New(nil), sch, nil, servicetest.QuietLog())

	created, err := scans.Create(ctx, scansvc.CreateScanRequest{
		ProjectID: "p1", Pipeline: "api_extract",
		Targets: []string{fixture.URL + "/static/app.js"}, Preset: "normal",
	})
	require.NoError(t, err)
	require.Equal(t, "api_extract", created.Scan.Pipeline)

	findings := count.NewStageFindings()
	reg := cancel.New()
	schedulerForRun := scheduler.New(store, q, scheduler.Config{PollInterval: 10 * time.Millisecond}, servicetest.QuietLog()).
		WithCancels(reg).WithFindings(findings)
	emit := contract.NewEmitFactory(store, store, findings, nil)
	execs := map[string]model.Executor{
		"api_extract": exec.APIExtract(apiextract.New(apiextract.Config{}, nil),
			exec.ExtractQuery(policy.ExecutionPolicy{}, policy.DefaultExtract())).WithOutputs(store),
	}
	pool := worker.New(q, execs, emit, worker.Config{
		Owner: "w", PollInterval: 10 * time.Millisecond, LeaseTTL: 2 * time.Second,
	}, servicetest.QuietLog()).WithCancels(reg)

	runCtx, stop := context.WithCancel(context.Background())
	defer stop()
	go func() { _ = schedulerForRun.Run(runCtx) }()
	go func() { _ = pool.Run(runCtx) }()

	require.Eventually(t, func() bool {
		sc, err := store.GetScan(ctx, created.Scan.ID)
		return err == nil && sc.Status.Terminal()
	}, 10*time.Second, 20*time.Millisecond, "fixed api_extract scan must settle")

	endpoints, err := store.ListEndpoints(ctx, model.EndpointQuery{ProjectID: "p1"})
	require.NoError(t, err)
	require.NotEmpty(t, endpoints)
	require.Contains(t, endpointKeys(endpoints), "GET "+fixture.URL+"/api/items")

	assets, err := store.ListAssets(ctx, asset.AssetQuery{ProjectID: "p1", Types: []asset.Type{asset.TypeURL}})
	require.NoError(t, err)
	var jsDoc *asset.Asset
	for _, a := range assets {
		if a.Value == fixture.URL+"/static/app.js" {
			jsDoc = a
		}
	}
	require.NotNil(t, jsDoc, "the fetched JS document becomes a URL asset")
	require.Equal(t, "js_document", jsDoc.Source)
	require.NotEmpty(t, jsDoc.Attrs["body_hash"])

	observations, err := store.ListObservations(ctx, model.ObservationQuery{ScanID: created.Scan.ID})
	require.NoError(t, err)
	foundJSDocumentObservation := false
	for _, obs := range observations {
		if obs.SubjectValue != fixture.URL+"/static/app.js" || obs.SubjectType != asset.TypeURL {
			continue
		}
		foundJSDocumentObservation = true
		require.Equal(t, "js_body:"+jsDoc.Attrs["body_hash"].(string), obs.State)
		require.NotContains(t, obs.Attrs, "body")
	}
	require.True(t, foundJSDocumentObservation, "the document observation records its content-addressed version")

	secrets, err := store.ListAssets(ctx, asset.AssetQuery{ProjectID: "p1", Types: []asset.Type{asset.TypeSecret}})
	require.NoError(t, err)
	require.Empty(t, secrets, "pipeline pins secrets=false; sensitive_scan owns secret mining")

	stages, err := store.ListStages(ctx, created.Scan.ID)
	require.NoError(t, err)
	require.Len(t, stages, 1)
	outputs, err := store.ListStageOutputs(ctx, stages[0].ID, 0, 100)
	require.NoError(t, err)
	require.Len(t, outputs, 2, "one endpoint candidate and one content-addressed JS document")
	for _, output := range outputs {
		require.NotContains(t, string(output.Record), `"body"`, "stage output never carries raw JS bytes")
	}
}

func endpointKeys(endpoints []*model.Endpoint) []string {
	out := make([]string, 0, len(endpoints))
	for _, e := range endpoints {
		out = append(out, e.Method+" "+e.URL)
	}
	return out
}
