package merger

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

func baseCfg(scope *Scope, enforce string) Config {
	return Config{ProjectID: "p1", ScanID: "s1", StageID: "st-s1", Capability: "resolve", Scope: scope, Enforcement: enforce}
}

func TestScopeHostMatch(t *testing.T) {
	sc, err := NewScope([]string{"example.com"}, nil)
	require.NoError(t, err)
	require.True(t, sc.InScope(asset.TypeSubdomain, "a.example.com"))
	require.True(t, sc.InScope(asset.TypeDomain, "example.com"))
	require.False(t, sc.InScope(asset.TypeSubdomain, "a.other.com"))
	require.False(t, sc.InScope(asset.TypeSubdomain, "notexample.com"))
	// Domains-only scope allows derived IPs.
	require.True(t, sc.InScope(asset.TypeIP, "203.0.113.1"))
}

func TestScopeCIDRMatch(t *testing.T) {
	sc, err := NewScope(nil, []string{"10.0.0.0/8"})
	require.NoError(t, err)
	require.True(t, sc.InScope(asset.TypeIP, "10.1.2.3"))
	require.False(t, sc.InScope(asset.TypeIP, "8.8.8.8"))
	require.True(t, sc.InScope(asset.TypePort, "10.1.2.3/443/tcp"))
	require.False(t, sc.InScope(asset.TypePort, "8.8.8.8/443/tcp"))
	// CIDR-only scope allows hostnames (cannot evaluate).
	require.True(t, sc.InScope(asset.TypeSubdomain, "a.example.com"))
}

func TestMergerStrictDropsOutOfScope(t *testing.T) {
	store := storagetest.Open(t)
	storagetest.SeedProject(t, store, "p1")
	storagetest.SeedScan(t, store, "p1", "s1")
	sc, _ := NewScope([]string{"example.com"}, nil)
	m := New(store, baseCfg(sc, Strict), nil)

	ok, err := m.Process(context.Background(), asset.Finding{Type: asset.TypeSubdomain, Value: "a.example.com"})
	require.NoError(t, err)
	require.True(t, ok)

	ok, err = m.Process(context.Background(), asset.Finding{Type: asset.TypeSubdomain, Value: "evil.com"})
	require.NoError(t, err)
	require.False(t, ok, "strict scope drops out-of-scope")

	assets, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p1"})
	require.NoError(t, err)
	require.Len(t, assets, 1, "only in-scope asset persisted")
}

func TestMergerDetectTagsOutOfScope(t *testing.T) {
	store := storagetest.Open(t)
	storagetest.SeedProject(t, store, "p1")
	storagetest.SeedScan(t, store, "p1", "s1")
	sc, _ := NewScope([]string{"example.com"}, nil)
	m := New(store, baseCfg(sc, Detect), nil)

	ok, err := m.Process(context.Background(), asset.Finding{Type: asset.TypeSubdomain, Value: "evil.com"})
	require.NoError(t, err)
	require.True(t, ok, "detect keeps out-of-scope")

	assets, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p1"})
	require.NoError(t, err)
	require.Len(t, assets, 1)
	require.Contains(t, assets[0].Tags, "out_of_scope")
}

func TestMergerEgressDropsPrivate(t *testing.T) {
	// Default egress is permissive for private space (internal scanning is the
	// primary use case) but always denies cloud metadata.
	{
		store := storagetest.Open(t)
		storagetest.SeedProject(t, store, "p1")
		storagetest.SeedScan(t, store, "p1", "s1")
		m := New(store, baseCfg(nil, Strict), nil)

		ok, err := m.Process(context.Background(), asset.Finding{Type: asset.TypeIP, Value: "10.0.0.1"})
		require.NoError(t, err)
		require.True(t, ok, "default egress keeps private targets")

		ok, err = m.Process(context.Background(), asset.Finding{Type: asset.TypeIP, Value: "169.254.169.254"})
		require.NoError(t, err)
		require.False(t, ok, "metadata is always denied by default")
	}

	// Explicit deny_private drops an out-of-scope private IP.
	{
		store := storagetest.Open(t)
		storagetest.SeedProject(t, store, "p1")
		storagetest.SeedScan(t, store, "p1", "s1")
		cfg := baseCfg(nil, Strict)
		cfg.Egress = &EgressPolicy{DenyPrivate: true}
		m := New(store, cfg, nil)
		ok, err := m.Process(context.Background(), asset.Finding{Type: asset.TypeIP, Value: "10.0.0.1"})
		require.NoError(t, err)
		require.False(t, ok, "explicit deny_private blocks out-of-scope private targets")
		ok, err = m.Process(context.Background(), asset.Finding{Type: asset.TypeIP, Value: "8.8.8.8"})
		require.NoError(t, err)
		require.True(t, ok)
	}

	// Explicit scope wins over deny_private: an operator-scoped internal host
	// is intentional (the primary XLens use case).
	{
		store := storagetest.Open(t)
		storagetest.SeedProject(t, store, "p1")
		storagetest.SeedScan(t, store, "p1", "s1")
		sc, _ := NewScope(nil, []string{"10.0.0.0/8"})
		cfg := baseCfg(sc, Strict)
		cfg.Egress = &EgressPolicy{DenyPrivate: true}
		m := New(store, cfg, nil)
		ok, err := m.Process(context.Background(), asset.Finding{Type: asset.TypeIP, Value: "10.0.0.1"})
		require.NoError(t, err)
		require.True(t, ok, "an in-scope private target is kept despite deny_private")
	}
}

func TestMergerRecordsObservationAndEdges(t *testing.T) {
	store := storagetest.Open(t)
	storagetest.SeedProject(t, store, "p1")
	storagetest.SeedScan(t, store, "p1", "s1")
	m := New(store, baseCfg(nil, Strict), nil)
	m.WithClock(func() time.Time { return time.Date(2026, 9, 20, 0, 0, 0, 0, time.UTC) })

	err := func() error {
		ok, err := m.Process(context.Background(), asset.Finding{
			Type:  asset.TypeSubdomain,
			Value: "a.example.com",
			Relations: []asset.FindingRelation{
				{Relation: asset.RelResolvesTo, Target: asset.Ref{Type: asset.TypeIP, Value: "8.8.8.8"}},
			},
		})
		if err != nil {
			return err
		}
		require.True(t, ok)
		return nil
	}()
	require.NoError(t, err)

	obs, err := store.ListObservations(context.Background(), model.ObservationQuery{ScanID: "s1"})
	require.NoError(t, err)
	require.Len(t, obs, 1)
	require.Equal(t, "alive", obs[0].State)
	require.Equal(t, asset.TypeSubdomain, obs[0].SubjectType)

	a, err := store.GetAsset(context.Background(), asset.ID("p1", asset.TypeSubdomain, "a.example.com"))
	require.NoError(t, err)
	edges, _, err := store.ListAssetEdges(context.Background(), a.ID)
	require.NoError(t, err)
	require.Len(t, edges, 1)
	require.Equal(t, asset.RelResolvesTo, edges[0].Relation)
}

// TestMergerEndpointAuthRequired: a 401/403 status on an endpoint finding is
// derived into Endpoint.AuthRequired so search_endpoints can triage the
// auth-gated surface without re-probing.
func TestMergerEndpointAuthRequired(t *testing.T) {
	store := storagetest.Open(t)
	storagetest.SeedProject(t, store, "p1")
	storagetest.SeedScan(t, store, "p1", "s1")
	m := New(store, baseCfg(nil, Strict), nil)

	proc := func(url string, status int) {
		ok, err := m.Process(context.Background(), asset.Finding{
			Type:   asset.TypeEndpoint,
			Value:  "GET " + url,
			Attrs:  map[string]any{"status_code": status},
			Source: "katana",
		})
		require.NoError(t, err)
		require.True(t, ok)
	}
	proc("https://a.example.com/login", 401)
	proc("https://a.example.com/admin", 403)
	proc("https://a.example.com/public", 200)

	eps, err := store.ListEndpoints(context.Background(), model.EndpointQuery{ProjectID: "p1"})
	require.NoError(t, err)
	require.Len(t, eps, 3)
	byURL := map[string]*model.Endpoint{}
	for _, e := range eps {
		byURL[e.URL] = e
	}
	require.True(t, byURL["https://a.example.com/login"].AuthRequired)
	require.True(t, byURL["https://a.example.com/admin"].AuthRequired)
	require.False(t, byURL["https://a.example.com/public"].AuthRequired)

	// Filter: auth_required=true returns only the gated endpoints.
	tru := true
	gated, err := store.ListEndpoints(context.Background(), model.EndpointQuery{ProjectID: "p1", AuthRequired: &tru})
	require.NoError(t, err)
	require.Len(t, gated, 2)
	fals := false
	pub, err := store.ListEndpoints(context.Background(), model.EndpointQuery{ProjectID: "p1", AuthRequired: &fals})
	require.NoError(t, err)
	require.Len(t, pub, 1)
	require.Equal(t, "https://a.example.com/public", pub[0].URL)

	// Host + path + param filters (recon query surface).
	hosted, err := store.ListEndpoints(context.Background(), model.EndpointQuery{ProjectID: "p1", Host: "a.example.com"})
	require.NoError(t, err)
	require.Len(t, hosted, 3)
	pathed, err := store.ListEndpoints(context.Background(), model.EndpointQuery{ProjectID: "p1", Path: "admin"})
	require.NoError(t, err)
	require.Len(t, pathed, 1)
}
