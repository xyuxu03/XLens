package ai

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

// NewModelHTTPClient builds the only HTTP client used for model discovery and
// completion. Every resolved address is checked at dial time (not merely when
// parsing BaseURL), environment proxies are ignored, and redirects are refused
// so credentials can neither leak cross-origin nor follow a public URL into a
// private network.
func NewModelHTTPClient(allowPrivate bool, timeout time.Duration) *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			return dialAllowed(ctx, dialer, network, host, port, allowPrivate)
		},
		ForceAttemptHTTP2:     true,
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: timeout,
		ExpectContinueTimeout: time.Second,
		IdleConnTimeout:       90 * time.Second,
	}
	return &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return fmt.Errorf("%w: model endpoint redirects are forbidden", ErrInvalidInput)
		},
	}
}

func dialAllowed(ctx context.Context, dialer *net.Dialer, network, host, port string, allowPrivate bool) (net.Conn, error) {
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	if zone := strings.LastIndexByte(host, '%'); zone >= 0 {
		if !allowPrivate {
			return nil, fmt.Errorf("%w: scoped model endpoint addresses require allow_private", ErrInvalidInput)
		}
		host = host[:zone]
	}
	addresses := []string{host}
	if ip, err := netip.ParseAddr(host); err == nil {
		if err := validateModelIP(ip, allowPrivate); err != nil {
			return nil, err
		}
		addresses = []string{ip.String()}
	} else {
		resolved, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, err
		}
		addresses = addresses[:0]
		for _, candidate := range resolved {
			ip, ok := netip.AddrFromSlice(candidate.IP)
			if !ok {
				continue
			}
			if err := validateModelIP(ip, allowPrivate); err != nil {
				// Fail closed if any DNS answer is forbidden. Connecting to a
				// different answer would make rebinding/round-robin checks flaky.
				return nil, err
			}
			addresses = append(addresses, ip.String())
		}
		if len(addresses) == 0 {
			return nil, fmt.Errorf("model endpoint resolved to no usable IP")
		}
	}
	var lastErr error
	for _, ip := range addresses {
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip, port))
		if err == nil {
			return &checkedConn{Conn: conn, allowPrivate: allowPrivate}, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("model endpoint connection failed")
	}
	return nil, lastErr
}

func validateModelIP(ip netip.Addr, allowPrivate bool) error {
	ip = ip.Unmap()
	if allowPrivate {
		return nil
	}
	// IsPrivate covers RFC1918 and IPv6 ULA. The additional checks cover local,
	// metadata/link-local, unspecified, multicast, documentation, benchmarking,
	// CGNAT and other non-global ranges rather than relying on IsGlobalUnicast.
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return fmt.Errorf("%w: model endpoint resolves to a non-public address (%s); set allow_private explicitly to permit it", ErrInvalidInput, ip)
	}
	blocked := []string{
		"100.64.0.0/10", "169.254.0.0/16", "192.0.0.0/24", "192.0.2.0/24",
		"198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/4",
		"240.0.0.0/4", "2001:db8::/32", "fe80::/10", "fc00::/7",
	}
	for _, raw := range blocked {
		prefix := netip.MustParsePrefix(raw)
		if prefix.Contains(ip) {
			return fmt.Errorf("%w: model endpoint resolves to a blocked address (%s)", ErrInvalidInput, ip)
		}
	}
	return nil
}

// checkedConn verifies the actual peer as a second line of defence around
// custom dialers and future transport changes.
type checkedConn struct {
	net.Conn
	allowPrivate bool
	checked      bool
}

func (c *checkedConn) Read(p []byte) (int, error) {
	if !c.checked {
		c.checked = true
		if !c.allowPrivate {
			if tcp, ok := c.RemoteAddr().(*net.TCPAddr); ok {
				if ip, valid := netip.AddrFromSlice(tcp.IP); valid {
					if err := validateModelIP(ip, false); err != nil {
						_ = c.Conn.Close()
						return 0, err
					}
				}
			}
		}
	}
	return c.Conn.Read(p)
}

// modelOrigin is the credential reuse boundary. Scheme, normalized hostname
// and effective port must all match; path changes alone do not invalidate a key.
func modelOrigin(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if port == "" {
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	return strings.ToLower(u.Scheme) + "://" + net.JoinHostPort(host, port)
}
