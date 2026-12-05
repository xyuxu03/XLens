package runtimecrawl

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseScopeRootValidation(t *testing.T) {
	for _, bad := range []string{
		"",
		"ftp://example.com/files",
		"javascript:alert(1)",
		"http://user:pass@example.com/",
		"not a url at all",
		"localhost:8080", // scheme-less, ambiguous
	} {
		_, err := parseScope(bad, nil)
		require.Error(t, err, "root %q must be rejected", bad)
	}
	for _, good := range []string{
		"http://127.0.0.1:8080/app",
		"https://Example.COM/", // host gets normalized
		"https://sub.example.com",
		"https://www.example.com:8443/#/route", // fragment dropped
	} {
		sc, err := parseScope(good, nil)
		require.NoError(t, err, "root %q must parse", good)
		require.NotEmpty(t, sc.rootURL)
	}
}

func TestParseScopeInvalidPatternFailsFast(t *testing.T) {
	// An invalid exclusion pattern must fail BEFORE any browser launches,
	// never silently crawl with half the policy applied.
	_, err := parseScope("https://example.com", []string{"[invalid"})
	require.ErrorContains(t, err, "compile out-of-scope pattern")
}

func TestScopeZoneDefaultIsRegistrableDomain(t *testing.T) {
	sc, err := parseScope("https://app.deep.example.com/", nil)
	require.NoError(t, err)
	require.Equal(t, "example.com", sc.zone)

	// The root's registrable domain plus its subdomains, any port.
	require.True(t, sc.hostAllowed("example.com"))
	require.True(t, sc.hostAllowed("shop.example.com"))
	require.True(t, sc.hostAllowed("a.b.example.com"))
	require.False(t, sc.hostAllowed("notexample.com"))
	require.False(t, sc.hostAllowed("example.com.evil.io"))
	require.False(t, sc.hostAllowed(""))

	// Sibling zones stay out.
	scIP, err := parseScope("http://10.0.0.5/", nil)
	require.NoError(t, err)
	require.True(t, scIP.hostAllowed("10.0.0.5"))
	require.False(t, scIP.hostAllowed("10.0.0.6"))
	require.False(t, scIP.hostAllowed("sub.10.0.0.5"))
}

func TestScopeAllow(t *testing.T) {
	sc, err := parseScope("https://example.com/", []string{`(?i)/admin/`, `analytics\.corp\.io`})
	require.NoError(t, err)

	allow := func(raw string) bool {
		u, ok := normalizeURL(raw)
		require.True(t, ok, raw)
		return sc.allow(u)
	}
	require.True(t, allow("https://example.com/"))
	require.True(t, allow("https://api.example.com/v1/users?x=1"))
	require.False(t, allow("https://example.com/admin/settings"))
	require.False(t, allow("https://analytics.corp.io/app.js"))
	require.False(t, allow("https://evil.example.com.attacker.io/x")) // suffix tricks
	// Template characters never become assets.
	for _, tmpl := range []string{
		"https://example.com/panel/*",
		"https://example.com/search?q={term}",
	} {
		_, ok := normalizeURL(tmpl)
		require.False(t, ok, "template URL %q must fail normalization", tmpl)
	}
}

func TestScopeGateBlocked(t *testing.T) {
	sc, err := parseScope("https://example.com/", []string{`out\.of\.scope`})
	require.NoError(t, err)

	// Non-HTTP(S) schemes die at the browser gate: data:, ws://, file://,
	// chrome:// must never leave Chrome. This is the scheme-escape path of
	// SSRF-style tricks.
	for _, raw := range []string{
		"data:image/png;base64,AAAA",
		"ws://mqtt.example.com/socket",
		"wss://mqtt.example.com/socket",
		"file:///etc/passwd",
		"chrome://settings",
		"javascript:fetch('/x')",
	} {
		blocked, _ := sc.gateBlocked(raw)
		require.True(t, blocked, "scheme %q must be gate-blocked", raw)
	}
	for _, raw := range []string{
		"https://cdn.thirdparty.io/app.js", // cross-origin loads continue: pages need them
		"http://example.com/api",           // same-origin
	} {
		blocked, _ := sc.gateBlocked(raw)
		require.False(t, blocked, "URL %q must pass the gate", raw)
	}
	blocked, outOfScope := sc.gateBlocked("https://out.of.scope.example.net/x")
	require.True(t, blocked)
	require.True(t, outOfScope, "operator exclusions must abort at the gate")
}

func TestNormalizeURL(t *testing.T) {
	got, ok := normalizeURL("  HTTPS://Example.COM:443/path?a=1#frag  ")
	require.True(t, ok)
	require.Equal(t, "https://example.com:443/path?a=1", got.String())

	// userinfo is a credential: always stripped, never emitted.
	got, ok = normalizeURL("http://admin:hunter2@example.com/admin")
	require.True(t, ok)
	require.Equal(t, "http://example.com/admin", got.String())
	require.Nil(t, got.User)

	// Non-HTTP(S) never becomes an asset: no faking file:// or dns:// into
	// the HTTP asset universe.
	for _, raw := range []string{"data:text/html,x", "ftp://h/f", "mailto:a@b.c", "blob:https://x/y"} {
		_, ok := normalizeURL(raw)
		require.False(t, ok, "%q must be rejected", raw)
	}
}

func TestResolveURL(t *testing.T) {
	base, ok := normalizeURL("http://example.com/app/page")
	require.True(t, ok)

	cases := map[string]string{
		"/docs":                    "http://example.com/docs",
		"other.html":               "http://example.com/app/other.html",
		"../up":                    "http://example.com/up",
		"//cdn.example.com/x":      "http://cdn.example.com/x",
		"https://sso.example.com/": "https://sso.example.com/",
	}
	for raw, want := range cases {
		u, ok := resolveURL(base, raw)
		require.True(t, ok, raw)
		require.Equal(t, want, u.String(), "resolve %q", raw)
	}
	for _, raw := range []string{"javascript:void(0)", "data:,x", "", "*", "a{b}"} {
		_, ok := resolveURL(base, raw)
		require.False(t, ok, "%q must fail resolution", raw)
	}
}

func TestRegistrableZoneLiterals(t *testing.T) {
	require.Equal(t, "example.com", registrableZone("a.b.example.com"))
	require.Equal(t, "127.0.0.1", registrableZone("127.0.0.1"))
	require.Equal(t, "localhost", registrableZone("localhost"))
	require.Equal(t, "example.com", registrableZone("example.com."))
}

func TestDangerousURLBlocksDestructiveNavigation(t *testing.T) {
	blocked := []string{
		"https://example.com/admin/logout",
		"https://example.com/session/sign-out",
		"https://example.com/users/delete/3?next=/",
		"https://example.com/reset-password",
		"https://example.com/zh/退出",
		// Query-driven actions block too (GET /admin?action=delete): the
		// conservative false positive (a contact form about "delete
		// requests") is the safe direction.
		"https://example.com/contact?subject=delete-request",
		"https://example.com/admin?action=logout",
	}
	for _, raw := range blocked {
		u, ok := normalizeURL(raw)
		require.True(t, ok)
		require.True(t, dangerousURL(u), "%s must be navigation-blocked", raw)
	}
	safe := []string{
		"https://example.com/docs",
		"https://example.com/users/3",
		"https://example.com/contact?subject=hello",
	}
	for _, raw := range safe {
		u, ok := normalizeURL(raw)
		require.True(t, ok)
		require.False(t, dangerousURL(u), "%s must stay navigable", raw)
	}
}

// TestScopeNeverWikimediaFalsePositive pins the pd suffix mechanics against
// the classic "example.com.attacker.io" and "notexample.com" confusions.
func TestScopeSuffixNotSubstring(t *testing.T) {
	sc, err := parseScope("https://www.example.com", nil)
	require.NoError(t, err)
	require.False(t, sc.hostAllowed("www.example.com.evil.io"))
	require.False(t, sc.hostAllowed("wwwexample.com"))
	require.True(t, sc.hostAllowed("www.example.com"))
}

func TestURLRoundTripKeepsObservedShape(t *testing.T) {
	// The emitted URL must be the observed one, not a templated one.
	raw := "http://example.com/users/7/items?sort=desc&cursor=abc"
	u, ok := normalizeURL(raw)
	require.True(t, ok)
	require.Equal(t, raw, u.String())
	var _ *url.URL = u
}
