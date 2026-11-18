package netx

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

// Rules is the lightweight outbound policy accepted by netx. It deliberately
// contains only functions and standard-library types so this package never
// depends on scanner, merger, or service policy types.
//
// AllowHost receives host:port (or a CIDR/range for raw scan adapters).
// AllowIP is called for every resolved address and, for direct connections,
// for the connected RemoteAddr as well. Nil callbacks allow that dimension.
// LookupIPAddr is an optional resolver seam, primarily for controlled tests.
// Key identifies equivalent rule sets to adapters that pool network engines.
// ProxyURL is carried with context-scoped rules for first-party HTTP clients.
type Rules struct {
	AllowHost    func(hostport string) bool
	AllowIP      func(ip netip.Addr) bool
	LookupIPAddr func(context.Context, string) ([]net.IPAddr, error)
	Key          string
	ProxyURL     string
}

// PublicOnlyRules returns the first-party SSRF boundary. Unlike scan egress,
// private space is denied by default here: notification and template URLs are
// not scan targets and have no per-project allow-list.
func PublicOnlyRules() Rules {
	return Rules{AllowIP: func(ip netip.Addr) bool {
		ip = ip.Unmap()
		return ip.IsValid() && !ip.IsPrivate() && !ip.IsLoopback() &&
			!ip.IsLinkLocalUnicast() && !ip.IsLinkLocalMulticast() &&
			!ip.IsMulticast() && !ip.IsUnspecified()
	}}
}

// DestinationDenied marks a scope/egress rejection before any target packet is
// sent. Callers can use errors.Is rather than matching error strings.
var DestinationDenied = errors.New("destination denied by outbound policy")

func denied(host string) error {
	return fmt.Errorf("%w: %s", DestinationDenied, host)
}

func (r Rules) hostAllowed(hostport string) bool {
	return r.AllowHost == nil || r.AllowHost(hostport)
}

func (r Rules) ipAllowed(ip netip.Addr) bool {
	return ip.IsValid() && (r.AllowIP == nil || r.AllowIP(ip.Unmap()))
}

func (r Rules) lookup(ctx context.Context, host string) ([]net.IPAddr, error) {
	if r.LookupIPAddr != nil {
		return r.LookupIPAddr(ctx, host)
	}
	return net.DefaultResolver.LookupIPAddr(ctx, host)
}

// ResolveAllowed resolves host and returns only addresses independently
// permitted by AllowIP. The original host is checked before DNS. An empty
// result is a policy error, never a silent success.
func ResolveAllowed(ctx context.Context, hostport string, rules Rules) ([]net.IPAddr, error) {
	host, _, err := net.SplitHostPort(hostport)
	if err != nil {
		return nil, fmt.Errorf("parse destination %q: %w", hostport, err)
	}
	if !rules.hostAllowed(hostport) {
		return nil, denied(hostport)
	}
	if ip, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
		if !rules.ipAllowed(ip) {
			return nil, denied(hostport)
		}
		return []net.IPAddr{{IP: net.ParseIP(ip.String()), Zone: ip.Zone()}}, nil
	}
	records, err := rules.lookup(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("resolve %s: %w", host, err)
	}
	allowed := make([]net.IPAddr, 0, len(records))
	for _, record := range records {
		ip, ok := netip.AddrFromSlice(record.IP)
		if !ok {
			continue
		}
		if record.Zone != "" {
			ip = ip.WithZone(record.Zone)
		}
		if rules.ipAllowed(ip) {
			allowed = append(allowed, record)
		}
	}
	if len(allowed) == 0 {
		return nil, denied(hostport)
	}
	return allowed, nil
}

// CheckDestination verifies that every answer for hostport is allowed. It is
// used before delegating DNS to an HTTP proxy: allowing a mixed answer set in
// that case could let the proxy select the denied address.
func CheckDestination(ctx context.Context, hostport string, rules Rules) error {
	allowed, err := ResolveAllowed(ctx, hostport, rules)
	if err != nil {
		return err
	}
	host, _, _ := net.SplitHostPort(hostport)
	if ip, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
		_ = ip
		return nil
	}
	all, err := rules.lookup(ctx, host)
	if err != nil {
		return fmt.Errorf("resolve %s: %w", host, err)
	}
	for _, record := range all {
		ip, ok := netip.AddrFromSlice(record.IP)
		if ok && !rules.ipAllowed(ip) {
			return denied(hostport)
		}
	}
	if len(allowed) == 0 {
		return denied(hostport)
	}
	return nil
}

// ContextDialer is implemented by net.Dialer and x/net/proxy context dialers.
type ContextDialer interface {
	DialContext(context.Context, string, string) (net.Conn, error)
}

// GuardedDialContext resolves, filters, and pins a connection to an allowed
// IP. Direct connections also revalidate RemoteAddr after connect. Passing a
// proxy context dialer pins the target address sent to that proxy; callers
// must not apply RemoteAddr policy to the proxy connection itself.
func GuardedDialContext(base ContextDialer, rules Rules) func(context.Context, string, string) (net.Conn, error) {
	return dialContext(base, rules, true)
}

func pinnedDialContext(base ContextDialer, rules Rules) func(context.Context, string, string) (net.Conn, error) {
	return dialContext(base, rules, false)
}

func dialContext(base ContextDialer, rules Rules, checkRemote bool) func(context.Context, string, string) (net.Conn, error) {
	if base == nil {
		base = &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	}
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, fmt.Errorf("parse destination %q: %w", address, err)
		}
		records, err := ResolveAllowed(ctx, address, rules)
		if err != nil {
			return nil, err
		}
		var lastErr error
		for _, record := range records {
			ip, ok := netip.AddrFromSlice(record.IP)
			if !ok {
				continue
			}
			if record.Zone != "" {
				ip = ip.WithZone(record.Zone)
			}
			conn, err := base.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if err != nil {
				lastErr = err
				continue
			}
			if checkRemote && !remoteAllowed(conn.RemoteAddr(), rules) {
				_ = conn.Close()
				return nil, denied(address)
			}
			_ = host // host remains available to TLS through the request URL/SNI.
			return conn, nil
		}
		if lastErr != nil {
			return nil, lastErr
		}
		return nil, denied(address)
	}
}

func remoteAllowed(addr net.Addr, rules Rules) bool {
	if addr == nil {
		return false
	}
	host, _, err := net.SplitHostPort(addr.String())
	if err != nil {
		host = addr.String()
	}
	ip, err := netip.ParseAddr(strings.Trim(host, "[]"))
	return err == nil && rules.ipAllowed(ip)
}

// ValidateURL enforces HTTP(S), no userinfo, default ports where necessary,
// and the destination policy. Redirect callbacks and proxy-backed transports
// use this for every hop.
func ValidateURL(ctx context.Context, raw string, rules Rules) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("destination must be an http(s) URL without userinfo")
	}
	hostport := u.Host
	if u.Port() == "" {
		if u.Scheme == "https" {
			hostport = net.JoinHostPort(u.Hostname(), "443")
		} else {
			hostport = net.JoinHostPort(u.Hostname(), "80")
		}
	}
	return CheckDestination(ctx, hostport, rules)
}

// GuardedTransport builds the common safe HTTP transport. Direct and SOCKS5
// paths pin validated target IPs. HTTP(S) proxies resolve remotely, so each
// request (including redirects) is validated before RoundTrip and mixed DNS
// answers are rejected.
func GuardedTransport(proxyURL string, rules Rules) (http.RoundTripper, error) {
	t, err := Transport(proxyURL)
	if err != nil {
		return nil, err
	}
	switch Scheme(proxyURL) {
	case "":
		t.DialContext = GuardedDialContext(nil, rules)
		return t, nil
	case "socks5":
		t.DialContext = pinnedDialContext(contextDialerFunc(t.DialContext), rules)
		return t, nil
	default:
		return &validatingTransport{base: t, rules: rules}, nil
	}
}

type contextDialerFunc func(context.Context, string, string) (net.Conn, error)

func (f contextDialerFunc) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	return f(ctx, network, address)
}

type validatingTransport struct {
	base  http.RoundTripper
	rules Rules
}

func (t *validatingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := ValidateURL(req.Context(), req.URL.String(), t.rules); err != nil {
		return nil, err
	}
	return t.base.RoundTrip(req)
}

// GuardedClient clones base (timeout, jar, and existing redirect policy are
// retained) and installs the common transport plus per-redirect validation.
func GuardedClient(base *http.Client, proxyURL string, rules Rules) (*http.Client, error) {
	rt, err := GuardedTransport(proxyURL, rules)
	if err != nil {
		return nil, err
	}
	if base == nil {
		base = http.DefaultClient
	}
	client := *base
	client.Transport = rt
	previous := base.CheckRedirect
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return fmt.Errorf("stopped after 10 redirects")
		}
		if err := ValidateURL(req.Context(), req.URL.String(), rules); err != nil {
			return err
		}
		if previous != nil {
			return previous(req, via)
		}
		return nil
	}
	return &client, nil
}

type rulesContextKey struct{}

// WithRules attaches scan policy to a context for adapters whose third-party
// query types cannot be extended without changing public capability contracts.
func WithRules(ctx context.Context, rules Rules) context.Context {
	return context.WithValue(ctx, rulesContextKey{}, rules)
}

// RulesFromContext retrieves policy installed by WithRules.
func RulesFromContext(ctx context.Context) (Rules, bool) {
	rules, ok := ctx.Value(rulesContextKey{}).(Rules)
	return rules, ok
}

// RedactURL removes userinfo before a proxy URL is logged. Invalid URLs are
// never echoed because they may still contain credentials.
func RedactURL(raw string) string {
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "<invalid proxy URL>"
	}
	u.User = nil
	return u.String()
}
