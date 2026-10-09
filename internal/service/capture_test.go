package service_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/service"
	"github.com/xyuxu/xlens/internal/storage/mem"
)

// fakeCaptureRuntime records lifecycle calls for the manager tests.
type fakeCaptureRuntime struct {
	mu     sync.Mutex
	closed bool
	listen string
}

func (f *fakeCaptureRuntime) Status() capability.CaptureStatus {
	f.mu.Lock()
	defer f.mu.Unlock()
	return capability.CaptureStatus{Enabled: !f.closed, Running: !f.closed, CAReady: true, Listen: f.listen}
}

func (f *fakeCaptureRuntime) CAPEM() ([]byte, error) { return []byte("PEM"), nil }

func (f *fakeCaptureRuntime) Close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true
}

func boolPtr(b bool) *bool { return &b }

func newCaptureTestSvc(t *testing.T) (*service.CaptureService, *[]*fakeCaptureRuntime, *mem.Store) {
	t.Helper()
	st := mem.New()
	ctx := context.Background()
	proj := &asset.Project{ID: "p1", Name: "cap-proj", CreatedAt: time.Now().UTC()}
	require.NoError(t, st.CreateProject(ctx, proj))
	projSvc := service.NewProjectService(st)

	var (
		mu   sync.Mutex
		rts  []*fakeCaptureRuntime
		seen []string
	)
	starter := func(proj *asset.Project, listen string) (service.CaptureRuntime, error) {
		mu.Lock()
		defer mu.Unlock()
		seen = append(seen, listen)
		rt := &fakeCaptureRuntime{listen: listen}
		rts = append(rts, rt)
		return rt, nil
	}
	svc := service.NewCaptureService(st, projSvc, starter, quietLog())
	return svc, &rts, st
}

func TestCaptureConfigValidation(t *testing.T) {
	ctx := context.Background()
	st := mem.New()
	proj := &asset.Project{ID: "p1", Name: "cap-proj", CreatedAt: time.Now().UTC()}
	require.NoError(t, st.CreateProject(ctx, proj))
	projSvc := service.NewProjectService(st)
	svc := service.NewCaptureService(st, projSvc, nil, quietLog())

	// enabled requires a project
	_, err := svc.SetConfig(ctx, service.SetCaptureConfigRequest{Enabled: boolPtr(true), Listen: "127.0.0.1:9999"})
	require.True(t, service.IsValidation(err))

	// enabled requires a resolvable project
	_, err = svc.SetConfig(ctx, service.SetCaptureConfigRequest{Enabled: boolPtr(true), Listen: "127.0.0.1:9999", Project: "nope"})
	require.True(t, service.IsValidation(err))

	// enabled requires a host:port listen
	_, err = svc.SetConfig(ctx, service.SetCaptureConfigRequest{Enabled: boolPtr(true), Listen: "not-an-addr", Project: "p1"})
	require.True(t, service.IsValidation(err))

	// disabling validates nothing and persists
	v, err := svc.SetConfig(ctx, service.SetCaptureConfigRequest{Enabled: boolPtr(false), Listen: "127.0.0.1:9999", Project: "p1"})
	require.NoError(t, err)
	require.False(t, v.Enabled)
}

func TestCaptureLifecycle(t *testing.T) {
	ctx := context.Background()
	svc, rts, _ := newCaptureTestSvc(t)

	// disabled by default
	require.False(t, svc.Status().Enabled)
	_, err := svc.CAPEM()
	require.Error(t, err, "no CA without the listener")

	// enable → started once
	v, err := svc.SetConfig(ctx, service.SetCaptureConfigRequest{Enabled: boolPtr(true), Listen: "127.0.0.1:9999", Project: "p1"})
	require.NoError(t, err)
	require.True(t, v.Enabled)
	require.True(t, v.Running)
	require.Len(t, *rts, 1)
	require.NotEmpty(t, v.Listen)

	// same config re-apply → no restart
	_, err = svc.SetConfig(ctx, service.SetCaptureConfigRequest{Enabled: boolPtr(true), Listen: "127.0.0.1:9999", Project: "p1"})
	require.NoError(t, err)
	require.Len(t, *rts, 1)
	require.False(t, (*rts)[0].closed, "re-apply must not stop the listener")

	// listen change → restart (old closed, new started)
	_, err = svc.SetConfig(ctx, service.SetCaptureConfigRequest{Enabled: boolPtr(true), Listen: "127.0.0.1:9998", Project: "p1"})
	require.NoError(t, err)
	require.Len(t, *rts, 2)
	require.True(t, (*rts)[0].closed, "old listener closed on restart")
	require.False(t, (*rts)[1].closed)

	// disable → stopped
	v, err = svc.SetConfig(ctx, service.SetCaptureConfigRequest{Enabled: boolPtr(false), Listen: "127.0.0.1:9998", Project: "p1"})
	require.NoError(t, err)
	require.False(t, v.Enabled)
	require.False(t, v.Running)
	require.True(t, (*rts)[1].closed)

	// CA needs the listener again
	_, err = svc.CAPEM()
	require.Error(t, err)
}

func TestCaptureBootFromPersistedConfig(t *testing.T) {
	ctx := context.Background()
	st := mem.New()
	proj := &asset.Project{ID: "p1", Name: "cap-proj", CreatedAt: time.Now().UTC()}
	require.NoError(t, st.CreateProject(ctx, proj))
	projSvc := service.NewProjectService(st)

	// persist an enabled config, then boot a fresh manager on the same store
	first := service.NewCaptureService(st, projSvc, func(*asset.Project, string) (service.CaptureRuntime, error) {
		return &fakeCaptureRuntime{}, nil
	}, quietLog())
	_, err := first.SetConfig(ctx, service.SetCaptureConfigRequest{Enabled: boolPtr(true), Listen: "127.0.0.1:9997", Project: "p1"})
	require.NoError(t, err)

	var started int
	second := service.NewCaptureService(st, projSvc, func(*asset.Project, string) (service.CaptureRuntime, error) {
		started++
		return &fakeCaptureRuntime{}, nil
	}, quietLog())
	second.Boot(ctx)
	require.Equal(t, 1, started, "boot must start the listener from the persisted config")
	require.True(t, second.Status().Enabled)
	second.Close()

	// disabled config → boot is a no-op
	require.NoError(t, st.SetSetting(ctx, service.SettingCaptureEnabled, "false"))
	third := service.NewCaptureService(st, projSvc, func(*asset.Project, string) (service.CaptureRuntime, error) {
		started++
		return &fakeCaptureRuntime{}, nil
	}, quietLog())
	third.Boot(ctx)
	require.Equal(t, 1, started, "boot must not start a disabled capture")
}

func TestCaptureStartFailureSurfaces(t *testing.T) {
	ctx := context.Background()
	st := mem.New()
	proj := &asset.Project{ID: "p1", Name: "cap-proj", CreatedAt: time.Now().UTC()}
	require.NoError(t, st.CreateProject(ctx, proj))
	projSvc := service.NewProjectService(st)

	svc := service.NewCaptureService(st, projSvc, func(*asset.Project, string) (service.CaptureRuntime, error) {
		return nil, errStartFail
	}, quietLog())
	v, err := svc.SetConfig(ctx, service.SetCaptureConfigRequest{Enabled: boolPtr(true), Listen: "127.0.0.1:9996", Project: "p1"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "capture start failed")
	require.NotNil(t, v)
	require.False(t, v.Running)
	require.NotEmpty(t, v.LastError, "the failure must stay visible in the config view")
}

// errStartFail is a starter failure stub.
var errStartFail = &service.ValidationError{Msg: "port in use"}
