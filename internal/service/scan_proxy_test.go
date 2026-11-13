package service_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/planner"
	"github.com/xyuxu/xlens/internal/scanner/queue"
	"github.com/xyuxu/xlens/internal/scanner/scheduler"
	"github.com/xyuxu/xlens/internal/service/contract"
	"github.com/xyuxu/xlens/internal/service/platform"
	"github.com/xyuxu/xlens/internal/service/project"
	"github.com/xyuxu/xlens/internal/service/scan"
	"github.com/xyuxu/xlens/internal/service/servicetest"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

type proxySnapshot struct {
	ProxyURL string `json:"proxy_url"`
}

// A project without a selection inherits the platform default.
func TestScanProxyDefaultInherited(t *testing.T) {
	st := storagetest.Open(t)
	ctx := context.Background()
	prox := platform.NewProxyService(st, st, st, servicetest.QuietLog())
	p, err := prox.Create(ctx, platform.CreateProxyRequest{Name: "clash", URL: "socks5://127.0.0.1:1080"})
	require.NoError(t, err)
	_, err = prox.SetDefault(ctx, p.ID)
	require.NoError(t, err)

	// no egress map and an explicit "" both mean "platform default"
	scan, _ := servicetest.ScanWithProxies(t, nil, prox)
	var snap proxySnapshot
	require.NoError(t, json.Unmarshal(scan.Policy, &snap))
	require.Equal(t, "socks5://127.0.0.1:1080", snap.ProxyURL)

	scan, _ = servicetest.ScanWithProxies(t, map[string]any{"proxy_id": ""}, prox)
	snap = proxySnapshot{}
	require.NoError(t, json.Unmarshal(scan.Policy, &snap))
	require.Equal(t, "socks5://127.0.0.1:1080", snap.ProxyURL)
}

// "direct" is an explicit bypass of the platform default.
func TestScanProxyDirectSelection(t *testing.T) {
	st := storagetest.Open(t)
	ctx := context.Background()
	prox := platform.NewProxyService(st, st, st, servicetest.QuietLog())
	p, err := prox.Create(ctx, platform.CreateProxyRequest{Name: "clash", URL: "socks5://127.0.0.1:1080"})
	require.NoError(t, err)
	_, err = prox.SetDefault(ctx, p.ID)
	require.NoError(t, err)

	scan, _ := servicetest.ScanWithProxies(t, map[string]any{"proxy_id": platform.ProxyDirect}, prox)
	var snap proxySnapshot
	require.NoError(t, json.Unmarshal(scan.Policy, &snap))
	require.Empty(t, snap.ProxyURL)
}

// A project can select a specific pool entry instead of the default.
func TestScanProxyProjectSelection(t *testing.T) {
	st := storagetest.Open(t)
	ctx := context.Background()
	prox := platform.NewProxyService(st, st, st, servicetest.QuietLog())
	def := servicetest.MustProxy(t, prox, "default", "socks5://10.0.0.1:1080")
	other, err := prox.Create(ctx, platform.CreateProxyRequest{Name: "corp", URL: "http://10.0.0.2:7890"})
	require.NoError(t, err)
	_, err = prox.SetDefault(ctx, def.ID)
	require.NoError(t, err)

	scan, _ := servicetest.ScanWithProxies(t, map[string]any{"proxy_id": other.ID}, prox)
	var snap proxySnapshot
	require.NoError(t, json.Unmarshal(scan.Policy, &snap))
	require.Equal(t, "http://10.0.0.2:7890", snap.ProxyURL)
}

// Without a platform default, unselected projects scan direct.
func TestScanProxyNoDefault(t *testing.T) {
	scan, _ := servicetest.ScanWithProxies(t, nil, nil)
	var snap proxySnapshot
	require.NoError(t, json.Unmarshal(scan.Policy, &snap))
	require.Empty(t, snap.ProxyURL)
}

// The per-stage snapshots (which jobs inherit at materialization) must
// carry the scan-level proxy too — verified through the persisted stage
// records.
func TestScanProxyStageSnapshots(t *testing.T) {
	st := storagetest.Open(t)
	ctx := context.Background()
	prox := platform.NewProxyService(st, st, st, servicetest.QuietLog())
	p, err := prox.Create(ctx, platform.CreateProxyRequest{Name: "clash", URL: "socks5://127.0.0.1:1080"})
	require.NoError(t, err)
	_, err = prox.SetDefault(ctx, p.ID)
	require.NoError(t, err)
	proj := &asset.Project{ID: "p1", Name: "proxy-proj", EgressPolicy: map[string]any{"proxy_id": ""}, CreatedAt: time.Now().UTC()}
	require.NoError(t, st.CreateProject(ctx, proj))

	svc := scan.NewScanService(st, st, st, planner.New(nil), scheduler.New(st, queue.New(st), scheduler.Config{}, servicetest.QuietLog()), nil, servicetest.QuietLog())
	svc.WithProxies(prox)
	res, err := svc.Create(ctx, scan.CreateScanRequest{
		ProjectID: "p1", Targets: []string{"example.com"}, Pipeline: "dns", Preset: "normal",
	})
	require.NoError(t, err)

	stages, err := st.ListStages(ctx, res.Scan.ID)
	require.NoError(t, err)
	require.NotEmpty(t, stages)
	for _, stg := range stages {
		var snap proxySnapshot
		require.NoError(t, json.Unmarshal(stg.Policy, &snap), "stage %s", stg.Name)
		require.Equal(t, "socks5://127.0.0.1:1080", snap.ProxyURL, "stage %s", stg.Name)
	}
}

// egress.proxy_id is validated on both create and patch: string type, and a
// reference that must exist in the pool.
func TestValidateEgressProxyID(t *testing.T) {
	st := storagetest.Open(t)
	ctx := context.Background()
	proj := &asset.Project{ID: "p1", Name: "egress-proj", CreatedAt: time.Now().UTC()}
	require.NoError(t, st.CreateProject(ctx, proj))
	prox := platform.NewProxyService(st, st, st, servicetest.QuietLog())
	p := servicetest.MustProxy(t, prox, "clash", "http://x:1")
	ps := project.NewProjectService(st).WithProxies(prox)

	_, err := ps.UpdateEgress(ctx, "p1", map[string]any{"proxy_id": p.ID})
	require.NoError(t, err)
	_, err = ps.UpdateEgress(ctx, "p1", map[string]any{"proxy_id": platform.ProxyDirect})
	require.NoError(t, err)
	_, err = ps.UpdateEgress(ctx, "p1", map[string]any{"proxy_id": ""})
	require.NoError(t, err)

	// non-string type rejected
	_, err = ps.UpdateEgress(ctx, "p1", map[string]any{"proxy_id": 42})
	require.True(t, contract.IsValidation(err))
	// unknown pool entry rejected at write time (no silent fallback-in)
	_, err = ps.UpdateEgress(ctx, "p1", map[string]any{"proxy_id": "pxy_missing"})
	require.True(t, contract.IsValidation(err))
	// legacy use_proxy key is gone
	_, err = ps.UpdateEgress(ctx, "p1", map[string]any{"use_proxy": true})
	require.True(t, contract.IsValidation(err))
}

// Stage snapshots carry the resolved scope + egress payload so executors
// enforce it scan-side (audit P0-2).
func TestScanEnforcementSnapshot(t *testing.T) {
	st := storagetest.Open(t)
	ctx := context.Background()
	proj := &asset.Project{
		ID: "p1", Name: "scoped",
		ScopeDomains: []string{"ksyun.com"},
		EgressPolicy: map[string]any{"deny_private": true},
		CreatedAt:    time.Now().UTC(),
	}
	require.NoError(t, st.CreateProject(ctx, proj))

	svc := scan.NewScanService(st, st, st, planner.New(nil), scheduler.New(st, queue.New(st), scheduler.Config{}, servicetest.QuietLog()), nil, servicetest.QuietLog())
	res, err := svc.Create(ctx, scan.CreateScanRequest{
		ProjectID: "p1", Targets: []string{"www.ksyun.com"}, Pipeline: "dns", Preset: "normal",
	})
	require.NoError(t, err)

	stages, err := st.ListStages(ctx, res.Scan.ID)
	require.NoError(t, err)
	require.NotEmpty(t, stages)
	for _, stg := range stages {
		var snap struct {
			Enforcement struct {
				ScopeDomains []string `json:"scope_domains"`
				Egress       struct {
					DenyPrivate bool `json:"deny_private"`
				} `json:"egress"`
			} `json:"enforcement"`
		}
		require.NoError(t, json.Unmarshal(stg.Policy, &snap), "stage %s", stg.Name)
		require.Equal(t, []string{"ksyun.com"}, snap.Enforcement.ScopeDomains, "stage %s", stg.Name)
		require.True(t, snap.Enforcement.Egress.DenyPrivate, "stage %s", stg.Name)
	}
}

// TestScanProxyRuntimeDefaultChange: the platform default can change at
// runtime (proxy settings page) without a restart; each NEW scan snapshots
// the CURRENT default, and already-running scans keep theirs.
func TestScanProxyRuntimeDefaultChange(t *testing.T) {
	st := storagetest.Open(t)
	ctx := context.Background()
	prox := platform.NewProxyService(st, st, st, servicetest.QuietLog())
	first, err := prox.Create(ctx, platform.CreateProxyRequest{Name: "first", URL: "socks5://127.0.0.1:1080"})
	require.NoError(t, err)
	second, err := prox.Create(ctx, platform.CreateProxyRequest{Name: "second", URL: "http://corp-proxy:7890"})
	require.NoError(t, err)
	_, err = prox.SetDefault(ctx, first.ID)
	require.NoError(t, err)
	proj := &asset.Project{ID: "p1", Name: "proxy-proj", EgressPolicy: nil, CreatedAt: time.Now().UTC()}
	require.NoError(t, st.CreateProject(ctx, proj))

	svc := scan.NewScanService(st, st, st, planner.New(nil), scheduler.New(st, queue.New(st), scheduler.Config{}, servicetest.QuietLog()), nil, servicetest.QuietLog())
	svc.WithProxies(prox)

	mkScan := func() proxySnapshot {
		res, err := svc.Create(ctx, scan.CreateScanRequest{
			ProjectID: "p1", Targets: []string{"example.com"}, Pipeline: "dns", Preset: "normal",
		})
		require.NoError(t, err)
		var snap proxySnapshot
		require.NoError(t, json.Unmarshal(res.Scan.Policy, &snap))
		return snap
	}

	require.Equal(t, "socks5://127.0.0.1:1080", mkScan().ProxyURL)

	// operator flips the platform default from the console; the NEXT scan
	// picks it up (no restart)
	_, err = prox.SetDefault(ctx, second.ID)
	require.NoError(t, err)
	require.Equal(t, "http://corp-proxy:7890", mkScan().ProxyURL)

	// clearing the default = direct egress for unselected projects
	_, err = prox.SetDefault(ctx, "")
	require.NoError(t, err)
	require.Empty(t, mkScan().ProxyURL)
}
