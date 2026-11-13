// Package servicetest holds the shared fixtures for the service-layer tests.
//
// The service package is split by domain, so helpers that several subpackage
// tests need cannot live in a _test.go file (those are package-private). This
// package is the single home for them; it is test-only but not itself a _test
// file, so every service subpackage can import it.
package servicetest

import (
	"context"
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
	"github.com/xyuxu/xlens/internal/service/orchestration"
	"github.com/xyuxu/xlens/internal/service/platform"
	"github.com/xyuxu/xlens/internal/service/scan"
	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// QuietLog discards output.
func QuietLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// NewScanSvc wires a ScanService over the in-memory store.
func NewScanSvc(st *storage.Store) *scan.ScanService {
	return scan.NewScanService(st, st, st, planner.New(nil),
		scheduler.New(st, queue.New(st), scheduler.Config{}, QuietLog()), nil, QuietLog())
}

// NewProxySvc wires a ProxyService over the in-memory store (which implements
// the proxy, settings and project stores).
func NewProxySvc(st *storage.Store) *platform.ProxyService {
	return platform.NewProxyService(st, st, st, QuietLog())
}

// MustProxy creates a proxy pool entry or fails the test.
func MustProxy(t *testing.T, svc *platform.ProxyService, name, url string) *model.Proxy {
	t.Helper()
	p, err := svc.Create(context.Background(), platform.CreateProxyRequest{Name: name, URL: url})
	require.NoError(t, err)
	return p
}

// NewSchedSvc wires a ScheduleService with a frozen clock.
func NewSchedSvc(st *storage.Store, scans *scan.ScanService, now time.Time) *orchestration.ScheduleService {
	return orchestration.NewScheduleService(st, st, QuietLog()).
		WithScans(scans).WithClock(func() time.Time { return now })
}

// SeedProject creates a project and returns its id.
func SeedProject(t *testing.T, s *storage.Store) string {
	t.Helper()
	p := &asset.Project{ID: "proj_test", Name: "intel-test", ScopeDomains: []string{"example.com"}, CreatedAt: time.Now()}
	require.NoError(t, s.CreateProject(context.Background(), p))
	return p.ID
}

// ScanWithProxies wires a ScanService + ProxyService over the mem store,
// creates a project with the given egress policy, and runs one scan.
func ScanWithProxies(t *testing.T, egress map[string]any, prox *platform.ProxyService) (*model.Scan, *storage.Store) {
	t.Helper()
	st := storagetest.Open(t)
	ctx := context.Background()
	if prox == nil {
		prox = NewProxySvc(st)
	}
	proj := &asset.Project{ID: "p1", Name: "proxy-proj", EgressPolicy: egress, CreatedAt: time.Now().UTC()}
	require.NoError(t, st.CreateProject(ctx, proj))

	svc := NewScanSvc(st)
	svc.WithProxies(prox)
	res, err := svc.Create(ctx, scan.CreateScanRequest{
		ProjectID: "p1", Targets: []string{"example.com"}, Pipeline: "dns", Preset: "normal",
	})
	require.NoError(t, err)
	return res.Scan, st
}

// SeedReportFixtures seeds a project with one scan-attributed asset plus an
// observation, and returns the scan id.
func SeedReportFixtures(t *testing.T, st *storage.Store) string {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: "proj_p", Name: "rep"}))
	res, err := NewScanSvc(st).Create(ctx, scan.CreateScanRequest{
		ProjectID: "proj_p", Strategy: "subdomain", Targets: []string{"example.com"},
	})
	require.NoError(t, err)
	sc := res.Scan
	require.Equal(t, 1, sc.Seq)

	now := time.Now()
	require.NoError(t, st.UpsertAsset(ctx, &asset.Asset{
		ID: "a-scan", ProjectID: "proj_p", Type: asset.TypeSubdomain, Value: "www.example.com",
		SourceScanID: sc.ID, FirstSeen: now, LastSeen: now,
	}))
	require.NoError(t, st.RecordObservation(ctx, &model.Observation{
		ID: "o1", ScanID: sc.ID, Capability: "subdomain",
		SubjectType: asset.TypeSubdomain, SubjectValue: "www.example.com", State: "new", ObservedAt: now,
	}))
	require.NoError(t, st.UpsertAsset(ctx, &asset.Asset{
		ID: "a-ip", ProjectID: "proj_p", Type: asset.TypeIP, Value: "93.184.216.34",
		FirstSeen: now.Add(time.Minute), LastSeen: now.Add(time.Minute),
	}))
	require.NoError(t, st.RecordObservation(ctx, &model.Observation{
		ID: "o2", ScanID: sc.ID, Capability: "resolve", SubjectType: asset.TypeIP,
		SubjectValue: "93.184.216.34", State: "new", ObservedAt: now.Add(time.Minute),
	}))
	return sc.ID
}
