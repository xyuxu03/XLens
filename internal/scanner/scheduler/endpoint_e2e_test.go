package scheduler_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/adapter/apiextract"
	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/cancel"
	"github.com/xyuxu/xlens/internal/scanner/count"
	"github.com/xyuxu/xlens/internal/scanner/exec"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/pipeline"
	"github.com/xyuxu/xlens/internal/scanner/policy"
	"github.com/xyuxu/xlens/internal/scanner/queue"
	"github.com/xyuxu/xlens/internal/scanner/scheduler"
	"github.com/xyuxu/xlens/internal/scanner/worker"
	"github.com/xyuxu/xlens/internal/service/contract"
	"github.com/xyuxu/xlens/internal/service/intel"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// crawlFake emits fixed crawl records pointing at the fixture server.
type crawlFake struct{ roots []string }

func (c crawlFake) Crawl(ctx context.Context, q capability.CrawlQuery, emit func(capability.CrawlResult) error) error {
	for _, r := range c.roots {
		if err := emit(capability.CrawlResult{URL: r, Method: "GET", StatusCode: 200, Tag: "dom", Source: "file"}); err != nil {
			return err
		}
	}
	return ctx.Err()
}

// TestApiDiscoveryEndToEnd drives the M6 pipeline (crawl → api_extract) with
// a real extractor adapter against a local fixture server: candidates land
// in the endpoint table, as endpoint assets with belongs_to webapp edges,
// and the QueryService surface (list_apis / webapp_apis / get_endpoint)
// returns them.
func TestApiDiscoveryEndToEnd(t *testing.T) {
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/openapi.json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"openapi":"3.0.0","paths":{
				"/api/users":{"get":{"parameters":[{"name":"limit","in":"query"}]}},
				"/api/orders":{"post":{}}}}`))
		case "/static/app.js":
			w.Header().Set("Content-Type", "application/javascript")
			_, _ = w.Write([]byte(`fetch("/api/items");
				const AWS_ACCESS_KEY_ID = "AKIAIOSFODNN7EXAMPLE";
				const apiHost = "http://10.1.2.3:8080/admin";`))
		case "/login":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<form action="/auth/login" method="POST"><input name="user"></form>`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(fixture.Close)

	store := storagetest.Open(t)
	require.NoError(t, store.CreateProject(context.Background(), &asset.Project{ID: "p1", Name: "m6"}))
	q := queue.New(store, queue.WithLeaseTTL(2*time.Second))

	execs := map[string]model.Executor{
		"crawl": exec.Crawl(crawlFake{roots: []string{
			fixture.URL + "/login",
			fixture.URL + "/static/app.js",
		}}, exec.CrawlQuery(policy.ExecutionPolicy{}, policy.CrawlOptions{})).WithOutputs(store),
		"api_extract": exec.APIExtract(apiextract.New(apiextract.Config{}, nil),
			exec.ExtractQuery(policy.ExecutionPolicy{}, policy.DefaultExtract())).WithOutputs(store),
	}

	findings := count.NewStageFindings()
	reg := cancel.New()
	sch := scheduler.New(store, q, scheduler.Config{PollInterval: 15 * time.Millisecond}, nil).
		WithCancels(reg).WithFindings(findings)
	emit := contract.NewEmitFactory(store, store, findings, nil)
	pool := worker.New(q, execs, emit, worker.Config{
		Owner: "w", PollInterval: 10 * time.Millisecond, LeaseTTL: 2 * time.Second,
	}, nil).WithCancels(reg)

	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	go func() { _ = sch.Run(ctx) }()
	go func() { _ = pool.Run(ctx) }()

	tmpl := &pipeline.Template{Name: "api_chain", Stages: []pipeline.StageTemplate{
		{Name: "crawl", Capability: pipeline.CapCrawl, Inputs: []pipeline.InputEdge{{From: pipeline.TargetSetSource, Convert: "targets_to_crawl_roots"}}},
		{Name: "api", Capability: pipeline.CapAPIExtract, Inputs: []pipeline.InputEdge{{From: "crawl"}}},
	}}
	plan := persistPlanTmpl(t, store, tmpl, []string{fixture.URL + "/login"})
	var sc *model.Scan
	require.Eventually(t, func() bool {
		s, err := store.GetScan(context.Background(), plan.Scan.ID)
		if err != nil {
			return false
		}
		sc = s
		return s.Status.Terminal()
	}, 10*time.Second, 20*time.Millisecond)
	require.Equal(t, model.ScanCompleted, sc.Status)

	// Endpoint table: authoritative openapi rows win over merge duplicates.
	endpoints, err := store.ListEndpoints(context.Background(), model.EndpointQuery{ProjectID: "p1"})
	require.NoError(t, err)
	byKey := map[string]*model.Endpoint{}
	for _, e := range endpoints {
		byKey[e.Method+" "+e.URL] = e
	}
	require.Contains(t, byKey, "GET "+fixture.URL+"/api/users", "openapi GET")
	require.Equal(t, "authoritative", byKey["GET "+fixture.URL+"/api/users"].Confidence)
	require.Equal(t, "openapi", byKey["GET "+fixture.URL+"/api/users"].Source)
	require.Len(t, byKey["GET "+fixture.URL+"/api/users"].Params, 1)
	require.Contains(t, byKey, "POST "+fixture.URL+"/api/orders")
	require.Contains(t, byKey, "POST "+fixture.URL+"/auth/login", "form candidate")
	require.Equal(t, "form", byKey["POST "+fixture.URL+"/auth/login"].Source)
	require.Contains(t, byKey, "GET "+fixture.URL+"/api/items", "js candidate")
	// The crawled /login page itself is a katana candidate.
	require.Contains(t, byKey, "GET "+fixture.URL+"/login")

	// Endpoint provenance: the asset URL each endpoint was mined from.
	require.Equal(t, fixture.URL+"/openapi.json", byKey["GET "+fixture.URL+"/api/users"].From)
	require.Equal(t, fixture.URL+"/static/app.js", byKey["GET "+fixture.URL+"/api/items"].From)
	require.Equal(t, fixture.URL+"/login", byKey["POST "+fixture.URL+"/auth/login"].From)

	// Secret assets (P1b): the AKIA key and the internal URL from app.js.
	secrets, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p1", Types: []asset.Type{asset.TypeSecret}})
	require.NoError(t, err)
	secretKinds := map[string]*asset.Asset{}
	for _, s := range secrets {
		kind, _ := s.Attrs["kind"].(string)
		secretKinds[kind] = s
	}
	require.Contains(t, secretKinds, "aws-access-key-id")
	require.Equal(t, "AKIAIOSFODNN7EXAMPLE", secretKinds["aws-access-key-id"].Value)
	require.Equal(t, fixture.URL+"/static/app.js", secretKinds["aws-access-key-id"].Attrs["from"])
	require.Contains(t, secretKinds, "internal-url")
	require.Equal(t, "http://10.1.2.3:8080/admin", secretKinds["internal-url"].Value)
	var secretEdge bool
	for _, s := range secrets {
		edges, _, err := store.ListAssetEdges(context.Background(), s.ID)
		require.NoError(t, err)
		for _, e := range edges {
			if e.Relation == asset.RelBelongsTo {
				secretEdge = true
			}
		}
	}
	require.True(t, secretEdge, "secret belongs_to webapp edge")

	// Endpoint assets + belongs_to webapp edge.
	assets, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p1", Types: []asset.Type{asset.TypeEndpoint}})
	require.NoError(t, err)
	require.NotEmpty(t, assets)
	var sawEdge bool
	for _, a := range assets {
		edges, _, err := store.ListAssetEdges(context.Background(), a.ID)
		require.NoError(t, err)
		for _, e := range edges {
			if e.Relation == asset.RelBelongsTo {
				sawEdge = true
			}
		}
	}
	require.True(t, sawEdge, "endpoint belongs_to webapp edge")

	// QueryService surface.
	queries := intel.NewQueryService(store, store)
	apis, err := queries.ListAPIs(context.Background(), "p1", 100)
	require.NoError(t, err)
	require.NotEmpty(t, apis)
	for _, a := range apis {
		require.Equal(t, "authoritative", a.Confidence)
	}
	webAPIs, err := queries.WebAppAPIs(context.Background(), "p1", fixture.URL, 100)
	require.NoError(t, err)
	require.NotEmpty(t, webAPIs)
	got, err := queries.GetEndpoint(context.Background(), byKey["GET "+fixture.URL+"/api/users"].ID)
	require.NoError(t, err)
	require.Equal(t, "GET", got.Method)
	require.Equal(t, "openapi", got.Source)
}
