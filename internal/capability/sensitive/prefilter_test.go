package sensitive

import (
	"context"
	"strings"
	"testing"
)

// builtinFixtures is the curated positive corpus for every built-in rule.
// Two invariants are enforced against it:
//
//  1. the keyword prefilter selects the rule for each fixture (no lost
//     recall — the parity test proves the class of bug is real);
//  2. the full-regex path actually matches each fixture (the fixtures are
//     also the engine's positive smoke corpus).
//
// A rule in the shared catalog without a fixture here fails the test — new
// rules must arrive with positives, or the invariants silently rot.
var builtinFixtures = map[string][]string{
	"aws-access-key-id":     {`token AKIAIOSFODNN7EXAMPLE here`},
	"aws-secret-access-key": {`aws_secret_access_key = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"`},
	"google-api-key":        {`key AIzaSyA1b2C3d4E5f6G7h8I9j0K1l2M3n4O5p6Q end`},
	"github-token":          {`github_token := "ghp_0123456789abcdefghijklmnopqrstuvwxyzABCD"`},
	"gitlab-token":          {`glpat-0123456789abcdefghij`},
	"slack-token":           {`xoxb-1234567890abcdefghij`},
	"stripe-key":            {`"sk_live_0123456789abcdefghijklmno"`},
	"twilio-api-key":        {`SK0123456789abcdef0123456789abcdef`},
	"sendgrid-key":          {`SG.0123456789abcdef0123.ABCDEFGHIJKLMNOP123456`},
	"private-key-block":     {`-----BEGIN OPENSSH PRIVATE KEY-----`},
	"jwt":                   {`eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0TWs4Bc`},
	"jdbc-url":              {`"jdbc:postgresql://admin:pw@host.internal:5432/prod"`},
	"db-connection-string":  {`"postgres://admin:hunter2@db.internal.corp:5432/prod"`},
	"internal-url":          {`"http://192.168.1.10:9090/metrics"`},
	"aliyun-access-key-id":  {`LTAI0123456789abcdefg`},
	"tencent-cloud-key":     {`secretId: "AKIDabcdefghijklmnopqrstuvwxyz012345"`},
	"generic-secret":        {`api_key: "8f4d2a91c7b3e6f0"`, `{"client_secret": "0123456789abcdef"}`, `api-key: "0123456789abcdef"`},
	"bearer-token":          {`Authorization: Bearer abcdefghijklmnopqrstuvwxyz12`},
}

// TestBuiltinRuleKeywordCoverage pins the prefilter superset invariant per
// rule: each built-in rule's keywords must hit on fixtures the regex itself
// matches. A rule missing from builtinFixtures fails — floating rules can
// no longer silently lose recall when their keywords drift.
func TestBuiltinRuleKeywordCoverage(t *testing.T) {
	e := mustEngine(t, Config{})
	for _, spec := range builtinRuleSpecs() {
		fixtures, ok := builtinFixtures[spec.ID]
		if !ok {
			t.Fatalf("builtin rule %q has no fixtures in builtinFixtures; add positives to keep the prefilter honest", spec.ID)
		}
		for _, sample := range fixtures {
			sel := e.selectRules(sample)
			selected := false
			for _, idx := range sel {
				if e.rules[idx].ID == spec.ID {
					selected = true
					break
				}
			}
			if !selected {
				t.Errorf("rule %q: prefilter did not select it for fixture %q — keywords %v would drop recall", spec.ID, sample, spec.Keywords)
			}
			res := e.Scan(context.Background(), Body{Data: []byte(sample)})
			var matched bool
			for _, f := range res.Findings {
				if f.RuleID == spec.ID {
					matched = true
				}
			}
			if !matched {
				t.Errorf("rule %q: full regex did not match its own fixture %q", spec.ID, sample)
			}
		}
	}
}

// TestPrefilterNeverOutrunsRegex: a window where NO keyword appears can
// never produce findings from keyword-bearing rules — the prefilter only
// ever trims regex work, nothing more.
func TestPrefilterNeverOutrunsRegex(t *testing.T) {
	e := mustEngine(t, Config{})
	res := e.Scan(context.Background(), Body{Data: []byte("completely innocent filler text without any credential shape")})
	if len(res.Findings) != 0 {
		t.Fatalf("keywordless noise produced findings: %v", ruleIDs(res.Findings))
	}
	for _, se := range res.Errors {
		if strings.Contains(se.Err, "AKIA") /* impossible, but */ {
			t.Error("error leaked match material")
		}
	}
}
