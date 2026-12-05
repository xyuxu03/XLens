package extract

import (
	"regexp"
	"sort"
	"strings"
	"testing"
)

// TestSecretSpecCatalogGuards pins the invariants of the single-source rule
// catalog that the JS miner and the sensitive-content engine share. The
// sensitive engine relies on every entry having a valid severity tier and
// lowercase keyword literals (keywords are folded to lowercase at compile
// time there, but the catalog should not need silent repair).
func TestSecretSpecCatalogGuards(t *testing.T) {
	specs := BuiltInSecretRules()
	if len(specs) == 0 {
		t.Fatal("builtin secret rule catalog is empty")
	}
	ids := make([]string, 0, len(specs))
	for _, s := range specs {
		ids = append(ids, s.ID)
		if s.Name == "" || s.Pattern == "" || s.Description == "" {
			t.Errorf("rule %q: name/pattern/description must all be set", s.ID)
		}
		switch s.Severity {
		case "info", "low", "medium", "high", "critical":
		default:
			t.Errorf("rule %q: invalid severity %q", s.ID, s.Severity)
		}
		if strings.TrimSpace(s.Severity) != s.Severity {
			t.Errorf("rule %q: severity is not trimmed", s.ID)
		}
		for _, kw := range s.Keywords {
			if kw == "" {
				t.Errorf("rule %q: empty keyword", s.ID)
			}
			if strings.ToLower(kw) != kw {
				t.Errorf("rule %q: keyword %q must be lowercase", s.ID, kw)
			}
		}
		if regexp.MustCompile(s.Pattern).MatchString("") {
			t.Errorf("rule %q: pattern matches the empty string (would explode scanning)", s.ID)
		}
	}
	sorted := append([]string(nil), ids...)
	sort.Strings(sorted)
	for i := 1; i < len(sorted); i++ {
		if sorted[i] == sorted[i-1] {
			t.Errorf("duplicate rule id %q in the shared catalog", sorted[i])
		}
	}
}

// TestSecretRuleKindsMatchCatalog pins that the compiled miner rules are
// exactly the catalog, in order — the "single source" promise made to the
// sensitive engine.
func TestSecretRuleKindsMatchCatalog(t *testing.T) {
	specs := BuiltInSecretRules()
	if len(secretRules) != len(specs) {
		t.Fatalf("compiled rules %d != catalog %d", len(secretRules), len(specs))
	}
	for i, spec := range specs {
		if secretRules[i].kind != spec.ID {
			t.Errorf("rule %d: compiled kind %q != catalog id %q", i, secretRules[i].kind, spec.ID)
		}
		if secretRules[i].re.String() != spec.Pattern {
			t.Errorf("rule %s: compiled pattern diverged from catalog", spec.ID)
		}
	}
}

// TestScoreSecretExported pins the exported scorer contract the sensitive
// engine depends on.
func TestScoreSecretExported(t *testing.T) {
	confidence, risk := ScoreSecret("aws-access-key-id", "AKIAIOSFODNN7EXAMPLE")
	if confidence != SecretConfidenceHigh || risk != "high" {
		t.Errorf("aws score = %q/%q, want high/high", confidence, risk)
	}
	confidence, _ = ScoreSecret("unknown-rule", "your-api-key")
	if confidence != SecretConfidenceLow {
		t.Errorf("placeholder score = %q, want low", confidence)
	}
}
