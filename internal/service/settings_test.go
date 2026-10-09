package service_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service"
	"github.com/xyuxu/xlens/internal/storage/mem"
)

// quietLog discards output (shared by the service tests).
func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// newProxySvc wires a ProxyService over the in-memory store (which implements
// the proxy, settings and project stores).
func newProxySvc(st *mem.Store) *service.ProxyService {
	return service.NewProxyService(st, st, st, quietLog())
}

func mustProxy(t *testing.T, svc *service.ProxyService, name, url string) *model.Proxy {
	t.Helper()
	p, err := svc.Create(context.Background(), service.CreateProxyRequest{Name: name, URL: url})
	require.NoError(t, err)
	return p
}

func TestProxyPoolCRUD(t *testing.T) {
	ctx := context.Background()
	st := mem.New()
	svc := newProxySvc(st)

	p := mustProxy(t, svc, "clash", "socks5://127.0.0.1:7890")
	require.NotEmpty(t, p.ID)
	require.Equal(t, "socks5", p.Scheme)
	require.True(t, p.Enabled)

	list, err := svc.List(ctx)
	require.NoError(t, err)
	require.Len(t, list, 1)

	got, err := svc.Get(ctx, p.ID)
	require.NoError(t, err)
	require.Equal(t, "clash", got.Name)

	upd, err := svc.Update(ctx, p.ID, service.CreateProxyRequest{Name: "clash-v2", URL: "http://10.0.0.2:7890", Note: "corp"})
	require.NoError(t, err)
	require.Equal(t, "clash-v2", upd.Name)
	require.Equal(t, "http", upd.Scheme)
	require.Equal(t, "corp", upd.Note)

	require.NoError(t, svc.Delete(ctx, p.ID))
	_, err = svc.Get(ctx, p.ID)
	require.ErrorIs(t, err, model.ErrNotFound)
}

func TestProxyValidation(t *testing.T) {
	ctx := context.Background()
	svc := newProxySvc(mem.New())

	for _, bad := range []string{"127.0.0.1:7890", "ftp://x", "://bad"} {
		_, err := svc.Create(ctx, service.CreateProxyRequest{Name: "x", URL: bad})
		require.True(t, service.IsValidation(err), "url %q must be rejected", bad)
	}
	_, err := svc.Create(ctx, service.CreateProxyRequest{URL: "http://x:1"})
	require.True(t, service.IsValidation(err), "empty name must be rejected")
	_, err = svc.Create(ctx, service.CreateProxyRequest{Name: "x"})
	require.True(t, service.IsValidation(err), "empty url must be rejected")

	// duplicate name rejected with a friendly error
	mustProxy(t, svc, "dup", "http://x:1")
	_, err = svc.Create(ctx, service.CreateProxyRequest{Name: "dup", URL: "http://y:2"})
	require.True(t, service.IsValidation(err))
}

func TestProxyDefaultLifecycle(t *testing.T) {
	ctx := context.Background()
	st := mem.New()
	svc := newProxySvc(st)
	p := mustProxy(t, svc, "clash", "socks5://127.0.0.1:7890")

	// no default yet
	d, err := svc.Default(ctx)
	require.NoError(t, err)
	require.Empty(t, d.URL)

	// set + read back
	d, err = svc.SetDefault(ctx, p.ID)
	require.NoError(t, err)
	require.Equal(t, p.ID, d.ID)
	require.Equal(t, "socks5://127.0.0.1:7890", d.URL)

	// an unknown id is rejected
	_, err = svc.SetDefault(ctx, "pxy_missing")
	require.True(t, service.IsValidation(err))

	// a disabled entry cannot be the default
	off := false
	_, err = svc.Update(ctx, p.ID, service.CreateProxyRequest{Name: "clash", URL: "socks5://127.0.0.1:7890", Enabled: &off})
	require.NoError(t, err)
	_, err = svc.SetDefault(ctx, p.ID)
	require.True(t, service.IsValidation(err))

	// clear
	d, err = svc.SetDefault(ctx, "")
	require.NoError(t, err)
	require.Empty(t, d.URL)
}

func TestProxyDefaultStaleTolerated(t *testing.T) {
	ctx := context.Background()
	st := mem.New()
	svc := newProxySvc(st)
	p := mustProxy(t, svc, "clash", "socks5://127.0.0.1:7890")
	_, err := svc.SetDefault(ctx, p.ID)
	require.NoError(t, err)

	// delete the row behind the service's back → the stale default reads as
	// "no default" instead of erroring every scan
	require.NoError(t, st.DeleteProxy(ctx, p.ID))
	d, err := svc.Default(ctx)
	require.NoError(t, err)
	require.Empty(t, d.URL)
}

func TestProxyDeleteGuards(t *testing.T) {
	ctx := context.Background()
	st := mem.New()
	svc := newProxySvc(st)
	p := mustProxy(t, svc, "clash", "socks5://127.0.0.1:7890")

	// a project selecting the proxy blocks deletion
	proj := &asset.Project{ID: "p1", Name: "proj-x", EgressPolicy: map[string]any{"proxy_id": p.ID}, CreatedAt: time.Now().UTC()}
	require.NoError(t, st.CreateProject(ctx, proj))
	err := svc.Delete(ctx, p.ID)
	require.True(t, service.IsValidation(err))
	require.Contains(t, err.Error(), "proj-x")

	// clear the reference → delete succeeds and auto-clears the default
	require.NoError(t, st.UpdateProjectEgress(ctx, "p1", nil))
	_, err = svc.SetDefault(ctx, p.ID)
	require.NoError(t, err)
	require.NoError(t, svc.Delete(ctx, p.ID))
	d, err := svc.Default(ctx)
	require.NoError(t, err)
	require.Empty(t, d.URL, "deleting the default entry clears the default")
}

func TestResolveEffectiveSelections(t *testing.T) {
	ctx := context.Background()
	st := mem.New()
	svc := newProxySvc(st)
	def := mustProxy(t, svc, "default", "socks5://10.0.0.1:1080")
	other := mustProxy(t, svc, "other", "http://10.0.0.2:7890")
	_, err := svc.SetDefault(ctx, def.ID)
	require.NoError(t, err)

	// "" = platform default
	require.Equal(t, "socks5://10.0.0.1:1080", svc.ResolveEffective(ctx, ""))
	// "direct" = explicit direct
	require.Empty(t, svc.ResolveEffective(ctx, service.ProxyDirect))
	// a specific entry
	require.Equal(t, "http://10.0.0.2:7890", svc.ResolveEffective(ctx, other.ID))

	// disabled/unreferenced entries fall back to the default, not an error
	off := false
	_, err = svc.Update(ctx, other.ID, service.CreateProxyRequest{Name: "other", URL: "http://10.0.0.2:7890", Enabled: &off})
	require.NoError(t, err)
	require.Equal(t, "socks5://10.0.0.1:1080", svc.ResolveEffective(ctx, other.ID))
	require.Equal(t, "socks5://10.0.0.1:1080", svc.ResolveEffective(ctx, "pxy_nope"))

	// no default + no selection = direct
	_, err = svc.SetDefault(ctx, "")
	require.NoError(t, err)
	require.Empty(t, svc.ResolveEffective(ctx, ""))
	require.Empty(t, svc.ResolveEffective(ctx, other.ID), "fallback with no default is direct")
}

func TestProxyServiceNilSettings(t *testing.T) {
	ctx := context.Background()
	st := mem.New()
	// settings store nil: reads degrade to no default, writes rejected cleanly
	svc := service.NewProxyService(st, nil, st, quietLog())
	d, err := svc.Default(ctx)
	require.NoError(t, err)
	require.Empty(t, d.URL)
	_, err = svc.SetDefault(ctx, "x")
	require.Error(t, err)
}
