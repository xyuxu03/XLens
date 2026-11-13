package fingerprint

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestCatalog ensures the read-only built-in view is deduplicated and sorted
// (the console paginates this slice server-side).
func TestCatalog(t *testing.T) {
	rules := Catalog()
	require.NotEmpty(t, rules)

	seen := make(map[string]struct{}, len(rules))
	for _, rule := range rules {
		key := collationKey(rule.Name, rule.Field, rule.Pattern)
		if _, dup := seen[key]; dup {
			t.Fatalf("duplicate catalog entry: %s|%s|%s", rule.Name, rule.Field, rule.Pattern)
		}
		seen[key] = struct{}{}
	}

	for i := 1; i < len(rules); i++ {
		require.LessOrEqual(t, rules[i-1].Name, rules[i].Name, "catalog must be name-sorted")
	}

	var arlHit, fscanHit bool
	for _, rule := range rules {
		if strings.Contains(rule.Name, "致远") {
			arlHit = true
		}
		if rule.Regex {
			fscanHit = true
		}
	}
	require.True(t, arlHit, "ARL corpus must be present")
	require.True(t, fscanHit, "fscan regex rules must be present")
}
