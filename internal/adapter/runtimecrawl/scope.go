package runtimecrawl

import (
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"

	"golang.org/x/net/publicsuffix"
)

// scope is the single source of crawl boundaries: the root's normalized URL,
// the root's registrable domain (zone) and the caller's out-of-scope regular
// expressions. All three control layers — frontier enqueue, the CDP Fetch
// gate, and the pre-emit check — consult one scope value so policy cannot
// diverge between layers.
//
// Default scope: the root's registrable domain and its subdomains (explicit
// ports allowed, mirroring the katana adapter). IP roots match their literal
// address. OutOfScope entries are regular expressions matched against the
// full URL, like katana's option of the same name.
type scope struct {
	rootURL string
	zone    string
	out     []*regexp.Regexp
}

// parseScope validates the root and compiles out-of-scope patterns up front.
// An invalid root or pattern is a caller error: the crawl refuses to start
// (without launching Chrome) rather than browse with a half-applied policy.
func parseScope(root string, outOfScope []string) (*scope, error) {
	// Userinfo in the ROOT is rejected outright (parsed before
	// normalization strips it): an operator passing credentials inside the
	// root URL is a misconfiguration that must be loud, not quietly crawled.
	if u, err := url.Parse(strings.TrimSpace(root)); err == nil && u.User != nil {
		return nil, fmt.Errorf("root %q must not embed userinfo", strings.TrimSpace(root))
	}
	rootURL, ok := normalizeURL(root)
	if !ok {
		return nil, fmt.Errorf("root %q is not a valid http(s) URL without userinfo or template characters", strings.TrimSpace(root))
	}
	s := &scope{rootURL: rootURL.String(), zone: registrableZone(rootURL.Hostname())}
	if s.zone == "" {
		return nil, fmt.Errorf("root %q has no usable host", rootURL.String())
	}
	for _, pattern := range outOfScope {
		trimmed := strings.TrimSpace(pattern)
		if trimmed == "" {
			continue
		}
		re, err := regexp.Compile(trimmed)
		if err != nil {
			return nil, fmt.Errorf("compile out-of-scope pattern %q: %w", trimmed, err)
		}
		s.out = append(s.out, re)
	}
	return s, nil
}

// registrableZone returns the registrable domain of host, or the literal
// host for IPs and names the PSL cannot classify (e.g. "localhost").
func registrableZone(hostname string) string {
	host := strings.ToLower(strings.TrimSuffix(hostname, "."))
	if host == "" {
		return ""
	}
	if net.ParseIP(host) != nil {
		return host
	}
	if zone, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil {
		return zone
	}
	return host
}

// hostAllowed implements the default same-zone rule: the root's registrable
// domain and any subdomain, with any port. IP roots match their literal
// address only — "sub.127.0.0.1" is a different (bogus) host, not a
// subdomain, and suffix-matching it would silently widen scope.
func (s *scope) hostAllowed(hostname string) bool {
	host := strings.ToLower(strings.TrimSuffix(hostname, "."))
	if host == "" {
		return false
	}
	if net.ParseIP(s.zone) != nil {
		return host == s.zone
	}
	return host == s.zone || strings.HasSuffix(host, "."+s.zone)
}

// allow is the layer-1/layer-3 verdict for one normalized URL: canonical
// http(s), in-zone host, and not matched by any out-of-scope pattern.
// Cross-origin URLs are rejected here for emission purposes; they are
// allowed through the browser gate so pages keep working (a page must load
// its CDN scripts), but never become formal CrawlResults.
func (s *scope) allow(u *url.URL) bool {
	if u == nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return false
	}
	if !s.hostAllowed(u.Hostname()) {
		return false
	}
	raw := u.String()
	if strings.ContainsAny(raw, "*{}") {
		return false // template/wildcard values are not concrete assets
	}
	for _, re := range s.out {
		if re.MatchString(raw) {
			return false
		}
	}
	return true
}

// gateBlocked reports whether a raw browser request URL must fail before it
// reaches the network (layer 2, the CDP Fetch gate). This is deliberately
// narrower than allow(): it only stops what must never leave the browser —
// non-HTTP(S) schemes (file://, chrome://, ws/wss, data:) and operator
// exclusions — because blocking third-party subresources would break the
// very pages the crawler is trying to render.
func (s *scope) gateBlocked(raw string) (blocked bool, outOfScope bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return true, false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
	default:
		return true, false
	}
	raw = strings.TrimSpace(raw)
	for _, re := range s.out {
		if re.MatchString(raw) {
			return true, true
		}
	}
	return false, false
}

// normalizeURL canonicalizes one absolute URL for emission:
//   - trimmed, no template/wildcard characters (*, {, });
//   - http or https scheme only — anything else (javascript:, data:, mailto:,
//     blob:, file:) can never be emitted as an asset;
//   - userinfo stripped: credentials in URLs are secrets and must never be
//     written to the asset graph;
//   - scheme and host lowercased, fragment dropped;
//   - path, query and port preserved exactly as observed.
//
// The result is the actual observed URL again — the crawler never emits
// fabricated/templated assets.
func normalizeURL(raw string) (*url.URL, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.ContainsAny(raw, "*{}") {
		return nil, false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, false
	}
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	u.User = nil
	u.Fragment = ""
	u.RawFragment = ""
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, false
	}
	if u.Host == "" {
		return nil, false
	}
	// The empty path and "/" are the same resource; canonicalize so the
	// root entry "http://host" and the DOM link "http://host/" share one
	// dedup identity instead of consuming a second page visit.
	if u.Path == "" {
		u.Path = "/"
	}
	return u, true
}

// normalizeKeepFragment canonicalizes like normalizeURL but PRESERVES the
// fragment: frontend hash routes (#/settings) carry the route identity in
// the fragment, and collapsing them onto the document URL would erase
// exactly the routing surface this adapter exists to discover.
func normalizeKeepFragment(raw string) (*url.URL, bool) {
	u, ok := normalizeURL(raw)
	if !ok || !strings.Contains(raw, "#") {
		return u, ok
	}
	withFrag, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return u, true
	}
	withFrag.Scheme = strings.ToLower(withFrag.Scheme)
	withFrag.Host = strings.ToLower(withFrag.Host)
	withFrag.User = nil
	if withFrag.Scheme != "http" && withFrag.Scheme != "https" || withFrag.Host == "" {
		return u, true
	}
	if withFrag.Path == "" {
		withFrag.Path = "/"
	}
	return withFrag, true
}

// normalizeForTag picks the canonical form per observation kind: routes and
// popups are live SPA locations (fragment kept); everything else is an HTTP
// asset (fragment dropped).
func normalizeForTag(tag, raw string) (*url.URL, bool) {
	if tag == "route" || tag == "popup" {
		return normalizeKeepFragment(raw)
	}
	return normalizeURL(raw)
}

// resolveURL resolves a possibly-relative reference (href, action, src)
// against base and normalizes the result. Failed resolutions — javascript:,
// data:, malformed values — return ok=false and are discarded by callers.
func resolveURL(base *url.URL, raw string) (*url.URL, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.ContainsAny(raw, "*{}") {
		return nil, false
	}
	ref, err := url.Parse(raw)
	if err != nil {
		return nil, false
	}
	u := base.ResolveReference(ref)
	u.User = nil // resolved URLs inherit base userinfo; never emit it
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	u.Fragment = ""
	u.RawFragment = ""
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, false
	}
	if u.Host == "" {
		return nil, false
	}
	return u, true
}
