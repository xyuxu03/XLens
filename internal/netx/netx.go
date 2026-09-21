// Package netx is the platform's unified outbound-proxy abstraction
// (ADR 0008): a single proxy URL (http://, https://, socks5://) is parsed
// once and exposed as both a net/http Transport and a proxy.Dialer.
//
// The scan engines (ProjectDiscovery) accept the URL through their own
// proxy options; netx is the canonical validation/parse point and the
// transport factory for any first-party HTTP client.
package netx

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/proxy"
)

// SupportedSchemes lists the accepted proxy URL schemes.
const SupportedSchemes = "http, https, socks5"

// Validate checks a proxy URL without constructing anything. Empty is valid
// (proxy disabled).
func Validate(proxyURL string) error {
	if proxyURL == "" {
		return nil
	}
	u, err := url.Parse(proxyURL)
	if err != nil {
		return fmt.Errorf("parse proxy url: %w", err)
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "socks5":
		if u.Host == "" {
			return fmt.Errorf("proxy url has no host")
		}
		return nil
	default:
		return fmt.Errorf("unsupported proxy scheme %q (supported: %s)", u.Scheme, SupportedSchemes)
	}
}

// Transport builds an http.Transport routed through the proxy. An empty
// proxyURL returns a plain transport. http/https proxies use the standard
// CONNECT mechanism; socks5 uses a x/net/proxy dialer.
func Transport(proxyURL string) (*http.Transport, error) {
	t := &http.Transport{
		DisableKeepAlives:     false,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}
	if proxyURL == "" {
		return t, nil
	}
	if err := Validate(proxyURL); err != nil {
		return nil, err
	}
	u, _ := url.Parse(proxyURL)
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		t.Proxy = http.ProxyURL(u)
		return t, nil
	case "socks5":
		d, err := proxy.FromURL(u, proxy.Direct)
		if err != nil {
			return nil, fmt.Errorf("socks5 dialer: %w", err)
		}
		cd, ok := d.(proxy.ContextDialer)
		if !ok {
			return nil, fmt.Errorf("socks5 dialer does not support context")
		}
		t.DialContext = cd.DialContext
		return t, nil
	}
	return nil, fmt.Errorf("unsupported proxy scheme")
}

// Dialer returns a raw-connection dialer for the proxy. Only socks5 proxies
// can carry arbitrary TCP; http/https proxies only support the HTTP layer
// (use Transport for those).
func Dialer(proxyURL string) (proxy.Dialer, error) {
	if proxyURL == "" {
		return proxy.Direct, nil
	}
	if err := Validate(proxyURL); err != nil {
		return nil, err
	}
	u, _ := url.Parse(proxyURL)
	if strings.ToLower(u.Scheme) != "socks5" {
		return nil, fmt.Errorf("raw dialer requires socks5 (got %q); use Transport instead", u.Scheme)
	}
	return proxy.FromURL(u, proxy.Direct)
}

// Scheme returns the lowercased scheme of the URL ("" when empty), for the
// per-engine capability matrix (e.g. naabu accepts socks5 only).
func Scheme(proxyURL string) string {
	if proxyURL == "" {
		return ""
	}
	u, err := url.Parse(proxyURL)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Scheme)
}
