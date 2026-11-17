package netx

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/proxy"
)

// GuardProxy is a loopback HTTP forward proxy that admits a request only when
// the destination passes the allow rule. Engines are pointed at it for all of
// their traffic (httpx redirects, katana crawl expansion, nuclei template
// requests, api_extract fetches), so the scope+egress boundary is enforced on
// every hop, not just on the seed targets (audit P0-1/P0-2).
//
// Both absolute-URI plain HTTP and CONNECT tunnels are supported; real egress
// optionally chains through an upstream proxy (http/https/socks5).
type GuardProxy struct {
	ln        net.Listener
	srv       *http.Server
	allow     func(hostport string) bool
	rules     Rules
	transport http.RoundTripper // plain-HTTP forwarding, upstream-aware
	upstream  string
	socks     proxy.Dialer // set when upstream is socks5 (CONNECT chaining)
}

// StartGuardProxy binds a loopback listener and serves until Close. Empty
// upstream means direct egress; otherwise every dial chains through it.
func StartGuardProxy(allow func(hostport string) bool, upstream string) (*GuardProxy, error) {
	if allow == nil {
		return nil, fmt.Errorf("guard proxy: nil allow rule")
	}
	return StartGuardProxyWithRules(Rules{AllowHost: allow}, upstream)
}

// StartGuardProxyWithRules additionally validates every resolved target IP and
// pins direct/SOCKS connections to the validated address.
func StartGuardProxyWithRules(rules Rules, upstream string) (*GuardProxy, error) {
	if rules.AllowHost == nil {
		return nil, fmt.Errorf("guard proxy: nil allow rule")
	}
	if err := Validate(upstream); err != nil {
		return nil, err
	}
	tr, err := GuardedTransport(upstream, rules)
	if err != nil {
		return nil, err
	}
	var socks proxy.Dialer
	if Scheme(upstream) == "socks5" {
		if socks, err = Dialer(upstream); err != nil {
			return nil, err
		}
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("guard proxy listen: %w", err)
	}
	p := &GuardProxy{ln: ln, allow: rules.AllowHost, rules: rules, transport: tr, upstream: upstream, socks: socks}
	p.srv = &http.Server{Handler: p, ReadHeaderTimeout: 15 * time.Second}
	go func() { _ = p.srv.Serve(ln) }()
	return p, nil
}

// URL is the proxy URL to hand to engines.
func (p *GuardProxy) URL() string { return "http://" + p.ln.Addr().String() }

// Close stops accepting connections and closes the listener.
func (p *GuardProxy) Close() { _ = p.srv.Close() }

func (p *GuardProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.EqualFold(r.Method, http.MethodConnect) {
		p.handleConnect(w, r)
		return
	}
	p.handlePlain(w, r)
}

func (p *GuardProxy) denied(w http.ResponseWriter, hostport string) {
	http.Error(w, "xlens guard proxy: destination out of scope/egress: "+hostport, http.StatusForbidden)
}

// handlePlain forwards absolute-URI HTTP requests after the allow check.
func (p *GuardProxy) handlePlain(w http.ResponseWriter, r *http.Request) {
	host := r.URL.Host
	if host == "" {
		host = r.Host
	}
	if !p.allow(host) || CheckDestination(r.Context(), withDefaultPort(host, "80"), p.rules) != nil {
		p.denied(w, host)
		return
	}
	out := r.Clone(r.Context())
	out.RequestURI = ""
	dropHopHeaders(out.Header)
	resp, err := p.transport.RoundTrip(out)
	if err != nil {
		http.Error(w, "xlens guard proxy: "+err.Error(), http.StatusBadGateway)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	for k, vs := range resp.Header {
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}
	dropHopHeaders(w.Header())
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

// handleConnect tunnels HTTPS traffic after the allow check.
func (p *GuardProxy) handleConnect(w http.ResponseWriter, r *http.Request) {
	target := r.Host
	if !p.allow(target) || CheckDestination(r.Context(), withDefaultPort(target, "443"), p.rules) != nil {
		p.denied(w, target)
		return
	}
	up, err := p.dialUpstream(r.Context(), target)
	if err != nil {
		http.Error(w, "xlens guard proxy: "+err.Error(), http.StatusBadGateway)
		return
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		_ = up.Close()
		http.Error(w, "hijack unsupported", http.StatusInternalServerError)
		return
	}
	client, rw, err := hj.Hijack()
	if err != nil {
		_ = up.Close()
		return
	}
	if _, err := rw.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil || rw.Flush() != nil {
		_ = up.Close()
		_ = client.Close()
		return
	}
	go tunnel(up, client)
	tunnel(client, up)
}

// tunnel copies in both directions, closing both ends when either finishes.
func tunnel(dst, src net.Conn) {
	_, _ = io.Copy(dst, src)
	_ = dst.Close()
	_ = src.Close()
}

// dialUpstream dials a CONNECT target directly, via socks5, or via an HTTP(S)
// upstream CONNECT.
func (p *GuardProxy) dialUpstream(ctx context.Context, addr string) (net.Conn, error) {
	addr = withDefaultPort(addr, "443")
	if err := CheckDestination(ctx, addr, p.rules); err != nil {
		return nil, err
	}
	switch Scheme(p.upstream) {
	case "":
		return GuardedDialContext(&net.Dialer{Timeout: 15 * time.Second}, p.rules)(ctx, "tcp", addr)
	case "socks5":
		if cd, ok := p.socks.(proxy.ContextDialer); ok {
			return pinnedDialContext(cd, p.rules)(ctx, "tcp", addr)
		}
		return nil, fmt.Errorf("socks5 dialer does not support context")
	default:
		return httpConnectTunnel(ctx, p.upstream, addr)
	}
}

func withDefaultPort(hostport, port string) string {
	if _, _, err := net.SplitHostPort(hostport); err == nil {
		return hostport
	}
	return net.JoinHostPort(strings.Trim(hostport, "[]"), port)
}

// httpConnectTunnel opens a tunnel to addr through an HTTP(S) proxy.
func httpConnectTunnel(ctx context.Context, upstream, addr string) (net.Conn, error) {
	u, err := url.Parse(upstream)
	if err != nil {
		return nil, err
	}
	conn, err := (&net.Dialer{Timeout: 15 * time.Second}).DialContext(ctx, "tcp", u.Host)
	if err != nil {
		return nil, err
	}
	if u.Scheme == "https" {
		tc := tls.Client(conn, &tls.Config{ServerName: u.Hostname()})
		if err := tc.HandshakeContext(ctx); err != nil {
			_ = conn.Close()
			return nil, err
		}
		conn = tc
	}
	auth := ""
	if u.User != nil {
		auth = "Proxy-Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte(u.User.String())) + "\r\n"
	}
	if _, err := fmt.Fprintf(conn, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n%s\r\n", addr, addr, auth); err != nil {
		_ = conn.Close()
		return nil, err
	}
	br := bufio.NewReader(conn)
	status, err := br.ReadString('\n')
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	if !strings.Contains(status, " 200") {
		_ = conn.Close()
		return nil, fmt.Errorf("upstream CONNECT refused: %s", strings.TrimSpace(status))
	}
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			_ = conn.Close()
			return nil, err
		}
		if line == "\r\n" || line == "\n" {
			break
		}
	}
	if br.Buffered() > 0 {
		return &bufferedConn{Conn: conn, r: br}, nil
	}
	return conn, nil
}

// bufferedConn serves bytes already pulled into the header buffer before the
// underlying connection (CONNECT tunnel read-ahead).
type bufferedConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *bufferedConn) Read(b []byte) (int, error) { return c.r.Read(b) }

var hopHeaders = []string{
	"Connection", "Proxy-Connection", "Keep-Alive", "Proxy-Authenticate",
	"Proxy-Authorization", "Te", "Trailer", "Transfer-Encoding", "Upgrade",
}

func dropHopHeaders(h http.Header) {
	for _, k := range hopHeaders {
		h.Del(k)
	}
}
