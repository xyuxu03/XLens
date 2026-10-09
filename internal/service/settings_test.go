package service_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/service"
)

// fakeSettingsStore is an in-memory SettingsStore for service tests.
type fakeSettingsStore struct {
	m   map[string]string
	err error
}

func newFakeSettingsStore() *fakeSettingsStore { return &fakeSettingsStore{m: map[string]string{}} }

func (f *fakeSettingsStore) GetSetting(_ context.Context, key string) (string, bool, error) {
	v, ok := f.m[key]
	return v, ok, f.err
}

func (f *fakeSettingsStore) SetSetting(_ context.Context, key, value string) error {
	f.m[key] = value
	return f.err
}

func (f *fakeSettingsStore) DeleteSetting(_ context.Context, key string) error {
	delete(f.m, key)
	return f.err
}

func TestSettingsProxyPrecedence(t *testing.T) {
	ctx := context.Background()
	st := newFakeSettingsStore()
	svc := service.NewSettingsService(st, "http://yaml-proxy:7890")

	// no override → yaml wins
	v, err := svc.Proxy(ctx)
	require.NoError(t, err)
	require.Equal(t, "http://yaml-proxy:7890", v.URL)
	require.Equal(t, "yaml", v.Source)

	// override wins over yaml
	_, err = svc.SetProxy(ctx, "socks5://127.0.0.1:1080")
	require.NoError(t, err)
	v, err = svc.Proxy(ctx)
	require.NoError(t, err)
	require.Equal(t, "socks5://127.0.0.1:1080", v.URL)
	require.Equal(t, "override", v.Source)
	require.Equal(t, "http://yaml-proxy:7890", v.YAMLURL)

	// clear → yaml resumes
	_, err = svc.ClearProxy(ctx)
	require.NoError(t, err)
	v, err = svc.Proxy(ctx)
	require.NoError(t, err)
	require.Equal(t, "yaml", v.Source)
}

func TestSettingsProxyExplicitDirect(t *testing.T) {
	ctx := context.Background()
	st := newFakeSettingsStore()
	svc := service.NewSettingsService(st, "http://yaml-proxy:7890")

	// empty url is a VALID override meaning direct egress (shadows yaml)
	_, err := svc.SetProxy(ctx, "")
	require.NoError(t, err)
	v, err := svc.Proxy(ctx)
	require.NoError(t, err)
	require.Equal(t, "", v.URL)
	require.Equal(t, "override", v.Source)
}

func TestSettingsProxyNoYaml(t *testing.T) {
	ctx := context.Background()
	svc := service.NewSettingsService(newFakeSettingsStore(), "")
	v, err := svc.Proxy(ctx)
	require.NoError(t, err)
	require.Equal(t, "none", v.Source)
	require.Empty(t, v.URL)
}

func TestSettingsProxyValidation(t *testing.T) {
	ctx := context.Background()
	svc := service.NewSettingsService(newFakeSettingsStore(), "")
	for _, bad := range []string{"127.0.0.1:7890", "ftp://x", "://bad"} {
		_, err := svc.SetProxy(ctx, bad)
		require.Error(t, err, "url %q must be rejected", bad)
	}
	// invalid value must NOT be persisted
	v, err := svc.Proxy(ctx)
	require.NoError(t, err)
	require.Empty(t, v.URL)
}

func TestSettingsProxyNilStore(t *testing.T) {
	ctx := context.Background()
	svc := service.NewSettingsService(nil, "http://yaml-proxy:7890")

	// reads degrade to yaml
	v, err := svc.Proxy(ctx)
	require.NoError(t, err)
	require.Equal(t, "yaml", v.Source)

	// writes are rejected cleanly
	_, err = svc.SetProxy(ctx, "socks5://127.0.0.1:1080")
	require.Error(t, err)
	_, err = svc.ClearProxy(ctx)
	require.Error(t, err)
}
