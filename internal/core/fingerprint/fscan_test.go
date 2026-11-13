package fingerprint

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestFscanRegexRule verifies the fscan regex matcher works against body
// text, including inline (?mi) flags.
func TestFscanRegexRule(t *testing.T) {
	names := MatchBuiltinAttrs(map[string]any{
		"body": `<html><head><title>AppSpace Portal</title></head></html>`,
	})
	require.Contains(t, names, "appspace")
}

// TestFscanWordAndRule verifies a word matcher with condition=and requires
// every word; a partial body must not hit.
func TestFscanWordAndRule(t *testing.T) {
	both := MatchBuiltinAttrs(map[string]any{
		"body": `window.__360loginflag = true; <h1>360安全路由</h1>`,
	})
	require.Contains(t, both, "360-安全路由")

	partial := MatchBuiltinAttrs(map[string]any{
		"body": `window.__360loginflag = true;`,
	})
	require.NotContains(t, partial, "360-安全路由")
}

// TestFscanHeaderRule verifies part=header rules read the serialized header
// map produced by the reducer.
func TestFscanHeaderRule(t *testing.T) {
	names := MatchBuiltinAttrs(map[string]any{
		"headers": map[string]string{"Server": "A2B WebServer"},
	})
	require.Contains(t, names, "a2b-webserver")
}

// TestFscanFaviconRule verifies favicon hash matching.
func TestFscanFaviconRule(t *testing.T) {
	names := MatchBuiltinAttrs(map[string]any{
		"favicon_hash": "1300107149",
	})
	require.Contains(t, names, "1panel")
}

// TestFscanWeakWordNeedsCorroboration ensures a single generic short word
// does not create a technology asset on its own.
func TestFscanWeakWordNeedsCorroboration(t *testing.T) {
	names := MatchBuiltinAttrs(map[string]any{
		"body": `<script>var odoo = 1;</script>`,
	})
	require.NotContains(t, names, "jquery-bbq")
}

// TestFscanHTMLRules verifies the browser-rendered path runs body rules.
func TestFscanHTMLRules(t *testing.T) {
	names := MatchBuiltinHTML(`<html><head><title>123solar dashboard</title></head></html>`)
	require.Contains(t, names, "123solar")
}

// TestLiteralHint keeps the regex prefilter conservative.
func TestLiteralHint(t *testing.T) {
	require.Equal(t, "appspace", literalHint(`(?mi)<title[^>]*>appspace.*?</title>`))
	require.Equal(t, "document", literalHint(`(?mi)(^|;)document\.cookie`))
	require.Empty(t, literalHint(`[a-z]{3}`))
}

// BenchmarkMatchBuiltinAttrs measures the cost of matching every probe
// response (ARL + fscan datasets) at the reducer's 2MB body ceiling.
func BenchmarkMatchBuiltinAttrs(b *testing.B) {
	body := strings.Repeat(`<div class="row"><a href="/app/index">Home</a></div>`+"\n", 22000)
	attrs := map[string]any{
		"body":           body,
		"title":          "Example Portal",
		"raw_headers":    "Server: nginx\nContent-Type: text/html; charset=utf-8\n",
		"favicon_hash":   "1300107149",
		"status_code":    200,
		"webserver":      "nginx",
		"content_length": int64(len(body)),
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = MatchBuiltinAttrs(attrs)
	}
}
