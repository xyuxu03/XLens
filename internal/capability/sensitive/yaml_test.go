package sensitive

import (
	"context"
	"strings"
	"testing"
)

func TestLoadYAMLDetectorsMultiDoc(t *testing.T) {
	// Two TruffleHog-style documents in one file, one with a verify block
	// that must be parsed but never executed.
	docs := `
name: internal-okta-token
keywords:
  - okta
  - ssws
severity: high
description: Okta SSWS token
regex:
  secret: '(?i)\b(ssws-[0-9a-zA-Z]{13,20})\b'
verify:
  endpoint: https://example.invalid/verify
  unsafe: true
  success_codes:
    - 200
---
name: "legacy-deploy-key"
keywords: [deploy_key]
severity: low
description: deploy key
value_group: 0
enabled: false
regex:
  secret: 'dk_[0-9a-z]{32}'
`
	specs, err := LoadYAMLDetectors([]byte(docs))
	if err != nil {
		t.Fatalf("LoadYAMLDetectors: %v", err)
	}
	if len(specs) != 2 {
		t.Fatalf("specs = %d, want 2", len(specs))
	}
	first := specs[0]
	if first.ID != "internal-okta-token" {
		t.Errorf("id fold: %q", first.ID)
	}
	if first.Severity != "high" || first.Pattern != `(?i)\b(ssws-[0-9a-zA-Z]{13,20})\b` {
		t.Errorf("first spec: %+v", first)
	}
	if len(first.Keywords) != 2 || first.Keywords[0] != "okta" {
		t.Errorf("keywords: %v", first.Keywords)
	}
	if first.Enabled != nil {
		t.Error("default enabled should stay nil (true)")
	}
	second := specs[1]
	if second.ValueGroup != 0 {
		t.Errorf("value_group: %d", second.ValueGroup)
	}
	if second.Enabled == nil || *second.Enabled {
		t.Error("enabled: false must round-trip")
	}

	// Only the enabled detector makes it into the engine snapshot.
	e := mustEngine(t, Config{CustomRules: specs})
	if len(e.Rules()) != len(builtinRuleSpecs())+1 {
		t.Fatalf("effective rules %d, want builtins + 1", len(e.Rules()))
	}
	res := e.Scan(context.Background(), Body{Data: []byte("token ssws-0123456789abcd is here")})
	found := false
	for _, f := range res.Findings {
		if f.RuleID == "internal-okta-token" && f.SecretValue() == "ssws-0123456789abcd" {
			found = true
			if f.Provider != ProviderCustom || f.Severity != "high" {
				t.Errorf("provider/severity: %q/%q", f.Provider, f.Severity)
			}
		}
	}
	if !found {
		t.Fatalf("yaml detector did not fire: %v", ruleIDs(res.Findings))
	}
	// The disabled one must not match its own pattern.
	if res := e.Scan(context.Background(), Body{Data: []byte("dk_0123456789abcdefghij0123456789ab")}); len(res.Findings) != 0 {
		t.Fatalf("disabled yaml detector fired: %v", ruleIDs(res.Findings))
	}
}

func TestLoadYAMLDetectorsKeywordPrefilterIntegrated(t *testing.T) {
	// A detector with keywords only runs when the keyword is present — its
	// keyword set is folded into the shared automaton.
	specs, err := LoadYAMLDetectors([]byte("name: weird-key\nkeywords: [zwxy]\nregex:\n  secret: 'ZWXY-[0-9]{8}'\n"))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	e := mustEngine(t, Config{CustomRules: specs})
	sel := e.selectRules("nothing relevant here")
	for _, idx := range sel {
		if e.rules[idx].ID == "weird-key" {
			t.Fatal("detector ran without its keyword in the window")
		}
	}
	sel = e.selectRules("prior art zwxy mention ZWXY-12345678")
	ran := false
	for _, idx := range sel {
		if e.rules[idx].ID == "weird-key" {
			ran = true
		}
	}
	if !ran {
		t.Fatal("prefilter did not select the custom detector on keyword hit")
	}
}

func TestLoadYAMLDetectorsDefaults(t *testing.T) {
	// Minimal document: severity defaults to medium, whole match selected.
	specs, err := LoadYAMLDetectors([]byte("name: minimal\nregex:\n  secret: 'MN-OPQ[0-9]+'\n"))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if specs[0].Severity != string(SeverityMedium) {
		t.Errorf("default severity: %q", specs[0].Severity)
	}
	e := mustEngine(t, Config{CustomRules: specs})
	res := e.Scan(context.Background(), Body{Data: []byte("code MN-OPQ12345 end")})
	if len(res.Findings) != 1 || res.Findings[0].SecretValue() != "MN-OPQ12345" {
		t.Fatalf("whole-match default broken: %v", ruleIDs(res.Findings))
	}
	if res.Findings[0].Severity != string(SeverityMedium) {
		t.Errorf("engine severity: %q", res.Findings[0].Severity)
	}
}

func TestLoadYAMLDetectorsRejects(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"empty file", "   \n", "no detectors found"},
		{"missing regex", "name: no-regex\nkeywords: [a]\n", "missing regex.secret"},
		{"missing name", "regex:\n  secret: 'x+'\n", "name is required"},
		{"duplicate names", "name: dup\nregex:\n  secret: 'x+'\n---\nname: dup\nregex:\n  secret: 'y+'\n", "duplicate detector"},
		{"unknown field", "name: x\nregexx:\n  secret: 'y+'\n", "field"},
		{"bad severity", "name: x\nseverity: extreme\nregex:\n  secret: 'x+'\n", "invalid severity"},
		{"bad pattern", "name: x\nregex:\n  secret: '('\n", "pattern"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := LoadYAMLDetectors([]byte(tc.in))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}
