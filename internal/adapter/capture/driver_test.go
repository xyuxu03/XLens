package capture

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
)

// TestDriverSessionHarvest drives a REAL proxify per-scan window: a request
// through the session proxy must land on the collector, filtered from
// CONNECT plumbing; Close releases the driver slot (ADR 0013).
func TestDriverSessionHarvest(t *testing.T) {
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	t.Cleanup(origin.Close)

	drv := NewDriver(filepath.Join(t.TempDir(), "ca"), 2, slog.Default())

	var mu sync.Mutex
	var got []capability.CapturedRequest
	sess, err := drv.Session("", func(r capability.CapturedRequest) {
		mu.Lock()
		defer mu.Unlock()
		got = append(got, r)
	})
	require.NoError(t, err)
	require.NotEmpty(t, sess.URL())
	t.Cleanup(sess.Close)

	pu, err := url.Parse(sess.URL())
	require.NoError(t, err)
	cl := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(pu)}}
	res, err := cl.Get(origin.URL + "/driver-e2e")
	require.NoError(t, err)
	_ = res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode)

	require.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(got) >= 1
	}, 3*time.Second, 20*time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	var hit *capability.CapturedRequest
	for i := range got {
		if got[i].URL == origin.URL+"/driver-e2e" {
			hit = &got[i]
		}
	}
	require.NotNil(t, hit, "harvested: %+v", got)
	require.Equal(t, http.MethodGet, hit.Method)
	require.Equal(t, http.StatusOK, hit.StatusCode)
	for _, r := range got {
		require.NotContains(t, r.URL, "CONNECT", "CONNECT plumbing must be filtered")
	}
}

// TestDriverSessionSemaphore bounds concurrent windows (DefaultMaxSessions
// default honored when 0).
func TestDriverSessionSemaphore(t *testing.T) {
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	t.Cleanup(origin.Close)

	drv := NewDriver(filepath.Join(t.TempDir(), "ca"), 1, slog.Default())
	s1, err := drv.Session("", func(capability.CapturedRequest) {})
	require.NoError(t, err)
	defer s1.Close()

	// Second session blocks on the semaphore until s1 releases.
	done := make(chan error, 1)
	go func() {
		_, err := drv.Session("", func(capability.CapturedRequest) {})
		done <- err
	}()
	select {
	case <-done:
		t.Fatal("second session must block while the single slot is held")
	case <-time.After(300 * time.Millisecond):
	}
	s1.Close()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(3 * time.Second):
		t.Fatal("second session never acquired the released slot")
	}
}

// TestDriverSessionUpstreamChain verifies the guard-chain seam: the session
// proxies through an upstream proxy it was given (the exec layer passes the
// job's guard proxy there).
func TestDriverSessionUpstreamChain(t *testing.T) {
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "via-chain")
	}))
	t.Cleanup(origin.Close)

	// Upstream = a recording forward proxy.
	var upstreamSaw bool
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Logf("upstream saw: method=%s uri=%s host=%s", r.Method, r.RequestURI, r.Host)
		if r.Method == http.MethodConnect {
			upstreamSaw = true
			w.WriteHeader(http.StatusOK)
			return
		}
		upstreamSaw = true
		// Plain-HTTP absolute-URI request (forward proxy form).
		_, _ = io.WriteString(w, "via-chain")
	}))
	t.Cleanup(up.Close)

	drv := NewDriver(filepath.Join(t.TempDir(), "ca"), 2, slog.Default())
	sess, err := drv.Session(up.URL, func(capability.CapturedRequest) {})
	require.NoError(t, err)
	defer sess.Close()

	pu, err := url.Parse(sess.URL())
	require.NoError(t, err)
	cl := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(pu)}}
	res, err := cl.Get(origin.URL + "/chain")
	require.NoError(t, err)
	_ = res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode)
	require.True(t, upstreamSaw, "capture window must chain onto the upstream (guard) proxy")
	_ = context.Background()
}
