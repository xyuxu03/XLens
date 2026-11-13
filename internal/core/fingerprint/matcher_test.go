package fingerprint

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestMatcherCatalogAndCustomRules verifies the DB-backed matcher handles both
// seeded catalog rules and operator-added rules, and applies the confidence
// gate to short generic words.
func TestMatcherCatalogAndCustomRules(t *testing.T) {
	rules := append(CatalogRules(), Rule{
		Name: "CustomTech", Field: FieldBody, Pattern: "custom-marker-xyz/",
	})
	m := NewMatcher(rules)

	names := m.Match(map[string]any{
		"body":  `<html><title>appspace</title> custom-marker-xyz/</html>`,
		"title": "appspace",
	})
	require.Contains(t, names, "appspace")
	require.Contains(t, names, "CustomTech")

	// A short generic word alone must not create a technology asset.
	weak := m.Match(map[string]any{"body": "odoo"})
	require.NotContains(t, weak, "jquery-bbq")
}

// BenchmarkMatcherMatch measures the per-probe cost of the full seeded
// library (~18k rules) at the reducer's 2MB body ceiling.
func BenchmarkMatcherMatch(b *testing.B) {
	m := NewMatcher(CatalogRules())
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
		_ = m.Match(attrs)
	}
}
