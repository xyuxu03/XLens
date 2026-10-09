package service_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/planner"
	"github.com/xyuxu/xlens/internal/scanner/queue"
	"github.com/xyuxu/xlens/internal/scanner/scheduler"
	"github.com/xyuxu/xlens/internal/service"
	"github.com/xyuxu/xlens/internal/storage/mem"
)

func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

type proxySnapshot struct {
	ProxyURL string `json:"proxy_url"`
}

func scanWithProxy(t *testing.T, egress map[string]any, proxyURL string) *model.Scan {
	t.Helper()
	st := mem.New()
	ctx := context.Background()
	proj := &asset.Project{ID: "p1", Name: "proxy-proj", EgressPolicy: egress, CreatedAt: time.Now().UTC()}
	require.NoError(t, st.CreateProject(ctx, proj))

	svc := service.NewScanService(st, st, st, planner.New(nil), scheduler.New(st, queue.New(st), scheduler.Config{}, quietLog()), nil, proxyURL, quietLog())
	res, err := svc.Create(ctx, service.CreateScanRequest{
		ProjectID: "p1", Targets: []string{"example.com"}, Pipeline: "dns", Preset: "normal",
	})
	require.NoError(t, err)
	return res.Scan
}

func TestScanProxySnapshotOptIn(t *testing.T) {
	scan := scanWithProxy(t, map[string]any{"use_proxy": true}, "socks5://127.0.0.1:1080")
	var snap proxySnapshot
	require.NoError(t, json.Unmarshal(scan.Policy, &snap))
	require.Equal(t, "socks5://127.0.0.1:1080", snap.ProxyURL)
}

func TestScanProxyRequiresOptIn(t *testing.T) {
	// no egress map → direct egress
	scan := scanWithProxy(t, nil, "socks5://127.0.0.1:1080")
	var snap proxySnapshot
	require.NoError(t, json.Unmarshal(scan.Policy, &snap))
	require.Empty(t, snap.ProxyURL)

	// explicit opt-out
	scan = scanWithProxy(t, map[string]any{"use_proxy": false}, "socks5://127.0.0.1:1080")
	snap = proxySnapshot{}
	require.NoError(t, json.Unmarshal(scan.Policy, &snap))
	require.Empty(t, snap.ProxyURL)
}

func TestScanProxyWithoutPlatformConfig(t *testing.T) {
	scan := scanWithProxy(t, map[string]any{"use_proxy": true}, "")
	var snap proxySnapshot
	require.NoError(t, json.Unmarshal(scan.Policy, &snap))
	require.Empty(t, snap.ProxyURL)
}

// The per-stage snapshots (which jobs inherit at materialization, ADR 0008)
// must carry the scan-level proxy too — verified through the persisted stage
// records.
func TestScanProxyStageSnapshots(t *testing.T) {
	st := mem.New()
	ctx := context.Background()
	proj := &asset.Project{ID: "p1", Name: "proxy-proj", EgressPolicy: map[string]any{"use_proxy": true}, CreatedAt: time.Now().UTC()}
	require.NoError(t, st.CreateProject(ctx, proj))

	svc := service.NewScanService(st, st, st, planner.New(nil), scheduler.New(st, queue.New(st), scheduler.Config{}, quietLog()), nil, "socks5://127.0.0.1:1080", quietLog())
	res, err := svc.Create(ctx, service.CreateScanRequest{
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

// egress.use_proxy is a validated boolean key on both create and patch.
func TestValidateEgressUseProxy(t *testing.T) {
	st := mem.New()
	ctx := context.Background()
	proj := &asset.Project{ID: "p1", Name: "egress-proj", CreatedAt: time.Now().UTC()}
	require.NoError(t, st.CreateProject(ctx, proj))
	ps := service.NewProjectService(st)

	_, err := ps.UpdateEgress(ctx, "p1", map[string]any{"use_proxy": true})
	require.NoError(t, err)
	_, err = ps.UpdateEgress(ctx, "p1", map[string]any{"use_proxy": "yes"})
	require.True(t, service.IsValidation(err))
}

// Stage snapshots carry the resolved scope + egress payload so executors
// enforce it scan-side (audit P0-2).
func TestScanEnforcementSnapshot(t *testing.T) {
	st := mem.New()
	ctx := context.Background()
	proj := &asset.Project{
		ID: "p1", Name: "scoped",
		ScopeDomains: []string{"ksyun.com"},
		EgressPolicy: map[string]any{"deny_private": true},
		CreatedAt:    time.Now().UTC(),
	}
	require.NoError(t, st.CreateProject(ctx, proj))

	svc := service.NewScanService(st, st, st, planner.New(nil), scheduler.New(st, queue.New(st), scheduler.Config{}, quietLog()), nil, "", quietLog())
	res, err := svc.Create(ctx, service.CreateScanRequest{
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

// TestScanProxyRuntimeOverride: the global proxy can change at runtime
// (settings page, DB > yaml) without a restart; each NEW scan snapshots the
// CURRENT effective proxy, and already-running scans keep theirs.
func TestScanProxyRuntimeOverride(t *testing.T) {
	st := mem.New()
	ctx := context.Background()
	proj := &asset.Project{ID: "p1", Name: "proxy-proj", EgressPolicy: map[string]any{"use_proxy": true}, CreatedAt: time.Now().UTC()}
	require.NoError(t, st.CreateProject(ctx, proj))

	current := "socks5://127.0.0.1:1080" // simulates the live settings value
	svc := service.NewScanService(st, st, st, planner.New(nil), scheduler.New(st, queue.New(st), scheduler.Config{}, quietLog()), nil, current, quietLog())
	svc.WithProxyProvider(func() string { return current })

	mkScan := func() proxySnapshot {
		res, err := svc.Create(ctx, service.CreateScanRequest{
			ProjectID: "p1", Targets: []string{"example.com"}, Pipeline: "dns", Preset: "normal",
		})
		require.NoError(t, err)
		var snap proxySnapshot
		require.NoError(t, json.Unmarshal(res.Scan.Policy, &snap))
		return snap
	}

	require.Equal(t, "socks5://127.0.0.1:1080", mkScan().ProxyURL)

	// operator flips the proxy from the console; the provider sees the new
	// value and the NEXT scan picks it up (no restart)
	current = "http://corp-proxy:7890"
	require.Equal(t, "http://corp-proxy:7890", mkScan().ProxyURL)

	// provider empty = direct egress, even though the static yaml value is set
	current = ""
	require.Empty(t, mkScan().ProxyURL)
}
