package bulkdns

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/miekg/dns"
	"github.com/stretchr/testify/require"
)

// Two simultaneous resolve jobs must share the accelerator-wide query cap;
// otherwise per-job worker pools multiply concurrency and cause DNS loss.
func TestBulkResolveSharesConcurrencyAcrossCalls(t *testing.T) {
	var active atomic.Int32
	var peak atomic.Int32
	handler := dns.HandlerFunc(func(w dns.ResponseWriter, r *dns.Msg) {
		n := active.Add(1)
		for {
			old := peak.Load()
			if n <= old || peak.CompareAndSwap(old, n) {
				break
			}
		}
		time.Sleep(15 * time.Millisecond)
		active.Add(-1)
		m := new(dns.Msg)
		m.SetReply(r)
		m.Rcode = dns.RcodeNameError
		_ = w.WriteMsg(m)
	})
	packetConn, err := net.ListenPacket("udp", "127.0.0.1:0")
	require.NoError(t, err)
	server := &dns.Server{PacketConn: packetConn, Net: "udp", Handler: handler}
	go func() { _ = server.ActivateAndServe() }()
	defer func() { _ = server.Shutdown() }()

	acc := New(nil, 4)
	names := make([]string, 20)
	for i := range names {
		names[i] = "nxdomain.example"
	}
	resolver := packetConn.LocalAddr().String()
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := acc.BulkResolve(context.Background(), names, []string{resolver})
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	require.LessOrEqual(t, peak.Load(), int32(4))
}

func TestBulkResolveDNSOverHTTPS(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Accept"); got != "application/dns-json" {
			t.Errorf("unexpected DoH Accept header %q", got)
		}
		if r.URL.Query().Get("name") == "nx.example" {
			_ = json.NewEncoder(w).Encode(map[string]any{"Status": 3})
			return
		}
		queryType := r.URL.Query().Get("type")
		answer := map[string]any{"type": 1, "data": "192.0.2.10"}
		if queryType == "28" {
			answer = map[string]any{"type": 28, "data": "2001:db8::10"}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"Status": 0, "Answer": []any{answer}})
	}))
	defer server.Close()

	acc := New(nil, 4).WithDNSOverHTTPS(server.URL)
	hits, err := acc.BulkResolve(context.Background(), []string{"alive.example", "nx.example"}, nil)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"192.0.2.10", "2001:db8::10"}, hits["alive.example"])
	require.NotContains(t, hits, "nx.example")
}

func TestDNSOverHTTPSFailover(t *testing.T) {
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer bad.Close()
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queryType := 1
		if r.URL.Query().Get("type") == "28" {
			queryType = 28
		}
		data := "192.0.2.20"
		if queryType == 28 {
			data = "2001:db8::20"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"Status": 0, "Answer": []map[string]any{{"type": queryType, "data": data}}})
	}))
	defer good.Close()

	acc := New(nil, 4).WithDNSOverHTTPS(bad.URL, good.URL)
	hits, err := acc.BulkResolve(context.Background(), []string{"alive.example"}, nil)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"192.0.2.20", "2001:db8::20"}, hits["alive.example"])
}
