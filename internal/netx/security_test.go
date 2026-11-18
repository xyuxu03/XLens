package netx

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func loopbackLookup(context.Context, string) ([]net.IPAddr, error) {
	return []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}, nil
}

func TestGuardedDialContextChecksResolvedIP(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer ln.Close()
	var accepted atomic.Int32
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			accepted.Add(1)
			_ = conn.Close()
		}
	}()

	rules := Rules{
		AllowIP:      func(ip netip.Addr) bool { return !ip.IsLoopback() },
		LookupIPAddr: loopbackLookup,
	}
	_, port, err := net.SplitHostPort(ln.Addr().String())
	require.NoError(t, err)
	_, err = GuardedDialContext(nil, rules)(context.Background(), "tcp", net.JoinHostPort("rebind.test", port))
	require.ErrorIs(t, err, DestinationDenied)
	require.Zero(t, accepted.Load(), "a denied DNS answer must never be dialed")

	rules.AllowIP = func(ip netip.Addr) bool { return ip.IsLoopback() }
	conn, err := GuardedDialContext(nil, rules)(context.Background(), "tcp", net.JoinHostPort("rebind.test", port))
	require.NoError(t, err, "an explicit private allow rule remains effective")
	require.NoError(t, conn.Close())
	require.Eventually(t, func() bool { return accepted.Load() == 1 }, time.Second, 10*time.Millisecond)
}

func TestGuardedDialContextRechecksRemoteAddr(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer ln.Close()
	go func() {
		conn, acceptErr := ln.Accept()
		if acceptErr == nil {
			_ = conn.Close()
		}
	}()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	base := contextDialerFunc(func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, ln.Addr().String())
	})
	rules := Rules{
		AllowIP: func(ip netip.Addr) bool { return ip == netip.MustParseAddr("192.0.2.10") },
		LookupIPAddr: func(context.Context, string) ([]net.IPAddr, error) {
			return []net.IPAddr{{IP: net.ParseIP("192.0.2.10")}}, nil
		},
	}
	// A test dialer deliberately ignores the pinned address and connects to
	// loopback. The post-connect check must still reject the connection.
	_, err = GuardedDialContext(base, rules)(context.Background(), "tcp", net.JoinHostPort("rebind.test", port))
	require.Error(t, err)
}

func TestGuardedClientValidatesRedirectAndResolvedIP(t *testing.T) {
	var deniedHits atomic.Int32
	denied := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		deniedHits.Add(1)
	}))
	defer denied.Close()
	allowed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, denied.URL, http.StatusFound)
	}))
	defer allowed.Close()

	rules := Rules{
		AllowIP:      func(ip netip.Addr) bool { return !ip.IsLoopback() },
		LookupIPAddr: loopbackLookup,
	}
	client, err := GuardedClient(nil, "", rules)
	require.NoError(t, err)
	client.Timeout = 2 * time.Second
	_, err = client.Get(allowed.URL)
	require.ErrorIs(t, err, DestinationDenied)
	require.Zero(t, deniedHits.Load())
}

func TestGuardedClientAllowsExplicitPrivateTarget(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "allowed")
	}))
	defer srv.Close()
	rules := Rules{
		AllowIP:      func(ip netip.Addr) bool { return ip.IsLoopback() },
		LookupIPAddr: loopbackLookup,
	}
	client, err := GuardedClient(nil, "", rules)
	require.NoError(t, err)
	resp, err := client.Get(strings.Replace(srv.URL, "127.0.0.1", "internal.test", 1))
	require.NoError(t, err)
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	require.Equal(t, "allowed", string(body))
}

func TestGuardProxyChecksResolvedIPForPlainAndConnect(t *testing.T) {
	for _, tlsServer := range []bool{false, true} {
		t.Run(map[bool]string{false: "plain", true: "connect"}[tlsServer], func(t *testing.T) {
			var hits atomic.Int32
			handler := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) })
			var srv *httptest.Server
			if tlsServer {
				srv = httptest.NewTLSServer(handler)
			} else {
				srv = httptest.NewServer(handler)
			}
			defer srv.Close()
			raw := strings.Replace(srv.URL, "127.0.0.1", "rebind.test", 1)
			u, err := url.Parse(raw)
			require.NoError(t, err)
			rules := Rules{
				AllowHost:    func(string) bool { return true },
				AllowIP:      func(ip netip.Addr) bool { return !ip.IsLoopback() },
				LookupIPAddr: loopbackLookup,
			}
			gp, err := StartGuardProxyWithRules(rules, "")
			require.NoError(t, err)
			defer gp.Close()
			_, err = testProxyClient(t, gp.URL(), tlsServer).Get(raw)
			if tlsServer {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			require.Zero(t, hits.Load(), u.Host)
		})
	}
}

func TestCheckDestinationRejectsMixedAnswersForRemoteProxy(t *testing.T) {
	rules := Rules{
		AllowIP: func(ip netip.Addr) bool { return !ip.IsLoopback() },
		LookupIPAddr: func(context.Context, string) ([]net.IPAddr, error) {
			return []net.IPAddr{{IP: net.ParseIP("192.0.2.1")}, {IP: net.ParseIP("127.0.0.1")}}, nil
		},
	}
	err := CheckDestination(context.Background(), "mixed.test:443", rules)
	require.ErrorIs(t, err, DestinationDenied)
}

func TestRedactURL(t *testing.T) {
	require.Equal(t, "http://proxy.example:8080", RedactURL("http://user:secret@proxy.example:8080"))
	require.NotContains(t, RedactURL("http://user:secret@"), "secret")
	require.False(t, errors.Is(DestinationDenied, context.Canceled))
}
