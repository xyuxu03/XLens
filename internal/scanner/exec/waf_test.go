package exec

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// TestCatchAllProbeRealServer: a server that returns the same body for every
// path is a catch-all (WAF/stub). The probe must detect it. This test runs
// with XLENS_WAF_PROBE explicitly ON (TestMain turns it off for the rest of
// the suite).
func TestCatchAllProbeRealServer(t *testing.T) {
	t.Setenv("XLENS_WAF_PROBE", "")

	// catch-all server: identical body for every path
	catchAll := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("未找到您访问站点和端口的相关配置 - iFlySec Herald"))
	}))
	defer catchAll.Close()

	// distinct server: different body per path (echo the path)
	distinct := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("page content for " + r.URL.Path))
	}))
	defer distinct.Close()

	ctx := context.Background()
	// catch-all origin → true
	if !catchAllOrigin(ctx, catchAll.URL, "", nil, 5*time.Second) {
		t.Errorf("catch-all server not detected (should be true)")
	}
	// distinct origin → false
	if catchAllOrigin(ctx, distinct.URL, "", nil, 5*time.Second) {
		t.Errorf("distinct server wrongly flagged as catch-all (should be false)")
	}
}

// TestDropCatchAllRoots: the shared helper filters catch-all origins out of
// a URL list while keeping real ones.
func TestDropCatchAllRoots(t *testing.T) {
	t.Setenv("XLENS_WAF_PROBE", "")

	catchAll := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("stub"))
	}))
	defer catchAll.Close()

	distinct := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("real " + r.URL.Path))
	}))
	defer distinct.Close()

	urls := []string{catchAll.URL + "/x", catchAll.URL + "/y", distinct.URL + "/z", "not-a-url"}
	out := dropCatchAllRoots(context.Background(), urls, "", nil, 5*time.Second)
	// catch-all origin's two URLs dropped; distinct + not-a-url kept
	if len(out) != 2 {
		t.Fatalf("expected 2 surviving URLs, got %d: %v", len(out), out)
	}
	for _, u := range out {
		if u == catchAll.URL+"/x" || u == catchAll.URL+"/y" {
			t.Errorf("catch-all URL not dropped: %s", u)
		}
	}
}
