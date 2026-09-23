package netx

import (
	"crypto/tls"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// testProxyClient builds an http.Client that routes everything through the
// given forward-proxy URL.
func testProxyClient(t *testing.T, proxyURL string, insecureTLS bool) *http.Client {
	t.Helper()
	pu, err := url.Parse(proxyURL)
	require.NoError(t, err)
	tr := &http.Transport{Proxy: http.ProxyURL(pu)}
	if insecureTLS {
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	}
	return &http.Client{Transport: tr, Timeout: 5 * time.Second}
}

func startGuard(t *testing.T, upstream string, allow func(string) bool) *GuardProxy {
	t.Helper()
	gp, err := StartGuardProxy(allow, upstream)
	require.NoError(t, err)
	t.Cleanup(gp.Close)
	return gp
}

func hostOnly(t *testing.T, rawURL string) string {
	t.Helper()
	u, err := url.Parse(rawURL)
	require.NoError(t, err)
	return u.Host
}

// Plain HTTP is forwarded when allowed and refused (403) when denied.
func TestGuardProxyPlainAllowDeny(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "hello")
	}))
	defer srv.Close()
	host := hostOnly(t, srv.URL)

	allowed := startGuard(t, "", func(h string) bool { return h == host })
	c := testProxyClient(t, allowed.URL(), false)
	resp, err := c.Get(srv.URL)
	require.NoError(t, err)
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, "hello", string(body))

	denied := startGuard(t, "", func(string) bool { return false })
	resp2, err := testProxyClient(t, denied.URL(), false).Get(srv.URL)
	require.NoError(t, err)
	defer resp2.Body.Close()
	require.Equal(t, http.StatusForbidden, resp2.StatusCode)
}

// HTTPS (CONNECT) tunnels are admitted when allowed.
func TestGuardProxyConnectAllowed(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "secure")
	}))
	defer srv.Close()
	host := hostOnly(t, srv.URL)

	gp := startGuard(t, "", func(h string) bool { return h == host })
	resp, err := testProxyClient(t, gp.URL(), true).Get(srv.URL)
	require.NoError(t, err)
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, "secure", string(body))
}

// A denied CONNECT is never tunneled (audit P0-1: metadata/reserved space).
// Go's client surfaces a refused CONNECT as an error, not a 403 response —
// either way the tunnel must not exist.
func TestGuardProxyConnectDenied(t *testing.T) {
	reached := false
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	defer srv.Close()

	gp := startGuard(t, "", func(string) bool { return false })
	_, err := testProxyClient(t, gp.URL(), true).Get(srv.URL)
	require.Error(t, err, "denied CONNECT must fail")
	require.Contains(t, err.Error(), "Forbidden")
	require.False(t, reached, "target must never receive the request")
}

// A redirect to a denied destination is blocked at the second hop — the case
// the old seed-only guard could not catch (audit P0-1).
func TestGuardProxyRedirectSecondHopBlocked(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "secret")
	}))
	defer target.Close()

	redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer redir.Close()

	redirHost := hostOnly(t, redir.URL)
	gp := startGuard(t, "", func(h string) bool { return h == redirHost })
	resp, err := testProxyClient(t, gp.URL(), false).Get(redir.URL)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusForbidden, resp.StatusCode)
}

// Upstream chaining: the guard proxy forwards through another (HTTP) proxy.
func TestGuardProxyUpstreamChaining(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "chained")
	}))
	defer srv.Close()

	upstream := startGuard(t, "", func(string) bool { return true })
	down := startGuard(t, upstream.URL(), func(string) bool { return true })

	// CONNECT path: downstream → httpConnectTunnel → upstream → target.
	resp, err := testProxyClient(t, down.URL(), true).Get(srv.URL)
	require.NoError(t, err)
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, "chained", string(body))
}

// Plain HTTP through a chained upstream.
func TestGuardProxyUpstreamChainingPlain(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "plain")
	}))
	defer srv.Close()

	upstream := startGuard(t, "", func(string) bool { return true })
	down := startGuard(t, upstream.URL(), func(string) bool { return true })

	resp, err := testProxyClient(t, down.URL(), false).Get(srv.URL)
	require.NoError(t, err)
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, "plain", string(body))
}
