package sensitive

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
)

func mustEngine(t *testing.T, cfg Config) *Engine {
	t.Helper()
	e, err := NewEngine(cfg)
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	return e
}

// fixtureBody mirrors the extract secret-mining fixtures so the engine is
// exercised against the exact strings the shared catalog must catch.
func fixtureBody() string {
	return `
		const accessKey = "AKIAIOSFODNN7EXAMPLE";
		const googleKey = "AIzaSyA1b2C3d4E5f6G7h8I9j0K1l2M3n4O5p6Q";
		const gh = "ghp_0123456789abcdefghijklmnopqrstuvwxyzABCD";
		const pem = "-----BEGIN RSA PRIVATE KEY-----";
		const token = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0TWs4Bc";
		const db = "postgres://admin:hunter2@db.internal.corp:5432/prod";
		const apikey = { "api-key": "8f4d2a91c7b3e6f0a5d8" };
		fetch("http://192.168.1.10:9090/metrics");
		Authorization: Bearer abcdefghijklmnopqrstuvwxyz123456
	`
}

func TestEngineBuiltinFindings(t *testing.T) {
	e := mustEngine(t, Config{})
	res := e.Scan(context.Background(), Body{
		URL:         "https://x.example.com/app.js",
		Data:        []byte(fixtureBody()),
		ContentType: "application/javascript",
	})
	if res.HasErrors() {
		t.Fatalf("unexpected errors: %+v", res.Errors)
	}
	byRule := map[string]Finding{}
	for _, f := range res.Findings {
		if _, seen := byRule[f.RuleID]; !seen {
			byRule[f.RuleID] = f
		}
	}
	for _, id := range []string{
		"aws-access-key-id", "google-api-key", "github-token", "private-key-block",
		"jwt", "db-connection-string", "internal-url", "bearer-token",
	} {
		f, ok := byRule[id]
		if !ok {
			t.Errorf("expected finding for rule %q; got %v", id, ruleIDs(res.Findings))
			continue
		}
		if f.Provider != ProviderBuiltin {
			t.Errorf("rule %s: provider %q, want builtin", id, f.Provider)
		}
		if f.FromURL != "https://x.example.com/app.js" {
			t.Errorf("rule %s: from %q", id, f.FromURL)
		}
		if f.Severity == "" || !ValidSeverity(f.Severity) {
			t.Errorf("rule %s: invalid severity %q", id, f.Severity)
		}
		if len(f.EvidenceHash) != 64 {
			t.Errorf("rule %s: evidence hash %q is not sha256 hex", id, f.EvidenceHash)
		}
	}
	aws := byRule["aws-access-key-id"]
	if aws.Severity != string(SeverityCritical) {
		t.Errorf("aws severity %q", aws.Severity)
	}
	if got := aws.SecretValue(); got != "AKIAIOSFODNN7EXAMPLE" {
		t.Errorf("aws secret value mismatch: internal accessor is broken")
	}
	if aws.Confidence != "high" {
		t.Errorf("aws confidence %q, want high (shared extract scoring)", aws.Confidence)
	}
}

// TestFindingsNeverLeakRawSecrets pins the safety contract: the redacted
// form, the context and any JSON serialization of a finding must never
// contain the raw secret.
func TestFindingsNeverLeakRawSecrets(t *testing.T) {
	e := mustEngine(t, Config{})
	res := e.Scan(context.Background(), Body{
		URL:  "https://x.example.com/app.js",
		Data: []byte(fixtureBody()),
	})
	if len(res.Findings) == 0 {
		t.Fatal("expected findings")
	}
	for _, f := range res.Findings {
		raw := f.SecretValue()
		if raw == "" {
			t.Fatalf("rule %s: no raw value stored", f.RuleID)
		}
		if strings.Contains(f.Redacted, raw) {
			t.Errorf("rule %s: redacted form contains the raw secret", f.RuleID)
		}
		if strings.Contains(f.Context, raw) {
			t.Errorf("rule %s: context contains the raw secret", f.RuleID)
		}
		// A finding's canonical rendering and JSON must both be safe.
		if strings.Contains(f.String(), raw) {
			t.Errorf("rule %s: String() contains the raw secret", f.RuleID)
		}
		blob, err := json.Marshal(&f)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		if strings.Contains(string(blob), raw) {
			t.Errorf("rule %s: JSON contains the raw secret: %s", f.RuleID, blob)
		}
	}
	// The whole scan result must be loggable.
	blob, err := json.Marshal(&res)
	if err != nil {
		t.Fatalf("marshal result: %v", err)
	}
	for _, f := range res.Findings {
		if strings.Contains(string(blob), f.SecretValue()) {
			t.Fatalf("rule %s: full result JSON leaks the raw secret", f.RuleID)
		}
	}
}

func TestEvidenceAndContentHashes(t *testing.T) {
	if ContentHash([]byte("abc")) != ContentHash([]byte("abc")) {
		t.Error("content hash not deterministic")
	}
	if ContentHash([]byte("abc")) == ContentHash([]byte("abd")) {
		t.Error("content hash collides on different input")
	}
	// Domain separation: evidence and content hashes differ for same bytes.
	if EvidenceHash("r", string("abc")) == ContentHash([]byte("abc")) {
		t.Error("evidence/content hash domains are not separated")
	}
	if EvidenceHash("rule-a", "s") == EvidenceHash("rule-b", "s") {
		t.Error("evidence hash must key on rule id")
	}
}

// TestCustomRuleEnableDisableSeverity covers the user-rule lifecycle: a
// disabled rule scans nothing, an enabled custom rule reports its own
// severity, and the toggle is an explicit spec/config action.
func TestCustomRuleEnableDisableSeverity(t *testing.T) {
	mk := func(enabled bool, severity string) Config {
		on := enabled
		return Config{CustomRules: []RuleSpec{{
			ID:       "acme-token",
			Name:     "Acme Token",
			Pattern:  `\b(ACME-[A-Za-z0-9]{12})\b`,
			Keywords: []string{"acme-"},
			Severity: severity,
			Enabled:  &on,
		}}}
	}
	enabled := mustEngine(t, mk(true, "high"))
	res := enabled.Scan(context.Background(), Body{Data: []byte("x ACME-0123456789ab y")})
	if len(res.Findings) != 1 {
		t.Fatalf("enabled custom rule: findings %v", ruleIDs(res.Findings))
	}
	f := res.Findings[0]
	if f.Provider != ProviderCustom || f.Severity != "high" {
		t.Errorf("provider=%q severity=%q", f.Provider, f.Severity)
	}
	if f.SecretValue() != "ACME-0123456789ab" {
		t.Errorf("custom rule value %q", f.SecretValue())
	}

	disabled := mustEngine(t, mk(false, "high"))
	res = disabled.Scan(context.Background(), Body{Data: []byte("x ACME-0123456789ab y")})
	if len(res.Findings) != 0 {
		t.Fatalf("disabled custom rule produced findings %v", ruleIDs(res.Findings))
	}
	for _, r := range disabled.Rules() {
		if r.ID == "acme-token" {
			t.Error("disabled rule must not be listed as effective")
		}
	}
}

// TestConfigValidation exercises every strict gate: limits, rule ids, empty
// patterns, empty-string matches, group ranges, severity values, rule caps,
// unknown disables, builtin collisions and duplicates.
func TestConfigValidation(t *testing.T) {
	cases := []struct {
		name string
		cfg  Config
		want string
	}{
		{"duplicate rule id", Config{CustomRules: []RuleSpec{
			{ID: "dup", Name: "A", Pattern: `\bx1\b`},
			{ID: "dup", Name: "B", Pattern: `\bx2\b`},
		}}, "duplicate rule id"},
		{"builtin collision", Config{CustomRules: []RuleSpec{
			{ID: "aws-access-key-id", Name: "Fake AWS", Pattern: `\bx\b`},
		}}, "collides with a built-in rule"},
		{"invalid regex", Config{CustomRules: []RuleSpec{
			{ID: "bad-re", Name: "Bad", Pattern: `(unclosed`},
		}}, "pattern"},
		{"empty pattern", Config{CustomRules: []RuleSpec{
			{ID: "empty", Name: "Empty", Pattern: ""},
		}}, "pattern is required"},
		{"matches empty string", Config{CustomRules: []RuleSpec{
			{ID: "empty-match", Name: "E", Pattern: `x*`},
		}}, "match the empty string"},
		{"group out of range", Config{CustomRules: []RuleSpec{
			{ID: "grp", Name: "G", Pattern: `\bx(\d)y\b`, ValueGroup: 2},
		}}, "value_group"},
		{"bad severity", Config{CustomRules: []RuleSpec{
			{ID: "sev", Name: "S", Pattern: `\bx\b`, Severity: "apocalyptic"},
		}}, "invalid severity"},
		{"bad rule id", Config{CustomRules: []RuleSpec{
			{ID: "bad id!", Name: "B", Pattern: `\bx\b`},
		}}, "rule id"},
		{"name required", Config{CustomRules: []RuleSpec{
			{ID: "ok-id", Name: "  ", Pattern: `\bx\b`},
		}}, "name is required"},
		{"huge pattern", Config{CustomRules: []RuleSpec{{
			ID: "big", Name: "Big", Pattern: `\bx` + strings.Repeat("a?", 2000) + `y\b`,
		}}}, "pattern is"},
		{"unknown disable", Config{DisableRules: []string{"no-such-rule"}}, "disable_rules"},
		{"disabling real builtin ok", Config{DisableRules: []string{"jwt"}}, ""},
		{"limit below floor", Config{Limits: func() Limits { l := DefaultLimits(); l.MaxBodyBytes = 10; return l }()}, "max_body_bytes"},
		{"overlap too big", Config{Limits: func() Limits { l := DefaultLimits(); l.ChunkBytes = 1 << 13; l.ChunkOverlap = 1 << 12; return l }()}, "chunk_overlap"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewEngine(tc.cfg)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("NewEngine err = %v, want %q", err, tc.want)
			}
		})
	}

	// Rule-count cap: fill beyond MaxRules.
	var many []RuleSpec
	limits := DefaultLimits()
	limits.MaxRules = 10
	for i := range 40 {
		many = append(many, RuleSpec{ID: fmt.Sprintf("r-%d", i), Name: "R", Pattern: `\bx\d`})
	}
	// 18 builtins + 40 customs > 10.
	if _, err := NewEngine(Config{CustomRules: many, Limits: limits}); err == nil || !strings.Contains(err.Error(), "exceeds limit 10") {
		t.Fatalf("rule cap not enforced: %v", err)
	}
}

// TestChunkBoundaryOverlapMatch: a secret straddling the window boundary is
// caught (not lost) and reported exactly once. Chunk sizes are floored at
// 4 KiB, so the geometry here mirrors production: a 20-byte AWS key placed
// exactly across the first 4 KiB boundary.
func TestChunkBoundaryOverlapMatch(t *testing.T) {
	limits := DefaultLimits()
	limits.ChunkBytes = 4096
	limits.ChunkOverlap = 512
	e := mustEngine(t, Config{Limits: limits})

	secret := "AKIAIOSFODNN7EXAMPLE" // 20 chars
	// Word-safe boundaries: the pad ends in a space so the leading \b of the
	// rule holds, and the secret occupies [4082,4102) — crossing the 4096
	// window edge inside its 20 bytes.
	body := strings.Repeat("a", 4081) + " " + secret + " " + strings.Repeat("b", 64)
	res := e.Scan(context.Background(), Body{Data: []byte(body)})
	aws := 0
	for _, f := range res.Findings {
		if f.RuleID == "aws-access-key-id" {
			aws++
		}
	}
	if aws != 1 {
		t.Fatalf("boundary-straddling token matched %d times, want exactly 1 (findings=%v)", aws, ruleIDs(res.Findings))
	}
}

// TestChunkBoundaryLongJWTWithDefaults: a >512-byte JWT crossing a window
// boundary under the PRODUCTION defaults is caught exactly once (the old
// 512-byte overlap lost exactly these; the 4096-byte default covers them).
// The kept value is still truncated to MaxMatchBytes — an explicit ceiling,
// not a detection change.
func TestChunkBoundaryLongJWTWithDefaults(t *testing.T) {
	e := mustEngine(t, Config{}) // DefaultLimits: 256 KiB windows, 4096 overlap

	// A >512-byte JWT: header and a long payload, base64url, dot-separated.
	// The old 512-byte overlap could not re-scan this span across a
	// boundary; the 4096-byte default covers it.
	jwt := "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9." + strings.Repeat("A", 641) + "." +
		strings.Repeat("B", 20)
	if len(jwt) <= 512 {
		t.Fatalf("fixture jwt is %d bytes, want >512", len(jwt))
	}
	chunk := e.EffectiveLimits().ChunkBytes
	// Place the token to cross the FIRST window boundary in the zone the old
	// 512-byte overlap could not re-scan: start at chunk-600.
	body := strings.Repeat("x", chunk-600-1) + " " + jwt + " " + strings.Repeat("y", 512)
	res := e.Scan(context.Background(), Body{Data: []byte(body)})
	jwts := 0
	for _, f := range res.Findings {
		if f.RuleID == "jwt" {
			jwts++
			if len(f.SecretValue()) != e.EffectiveLimits().MaxMatchBytes {
				t.Fatalf("kept value length = %d, want truncated to max_match_bytes=%d",
					len(f.SecretValue()), e.EffectiveLimits().MaxMatchBytes)
			}
		}
	}
	if jwts != 1 {
		t.Fatalf("boundary-crossing >512B JWT matched %d times, want exactly 1 (findings=%v)", jwts, ruleIDs(res.Findings))
	}

	// The same token under a (still legal) engine whose overlap is merely
	// max_match_bytes=512 is what the new default protects against: with the
	// token straddling the boundary outside the tiny overlap it is LOST.
	// This documents the ceiling — no unbounded-token support.
	tiny := mustEngine(t, Config{Limits: func() Limits {
		l := DefaultLimits()
		l.ChunkBytes = 4096
		l.ChunkOverlap = 512 // legal: overlap >= max_match_bytes
		return l
	}()})
	small := strings.Repeat("x", 4096-600-1) + " " + jwt + " " + strings.Repeat("y", 512)
	smallRes := tiny.Scan(context.Background(), Body{Data: []byte(small)})
	lost := true
	for _, f := range smallRes.Findings {
		if f.RuleID == "jwt" {
			lost = false
		}
	}
	if !lost {
		t.Fatalf("512-byte overlap unexpectedly matched the %d-byte token across the boundary; the miss is the documented ceiling", len(jwt))
	}
}

// TestPrefilterRecallParity is THE recall guard: scanning a multi-window
// corpus with the keyword prefilter must produce the exact same finding set
// as scanning with every rule on every window. Any divergence is a
// prefilter bug (lost recall) or a full-scan bug — either is fatal.
func TestPrefilterRecallParity(t *testing.T) {
	corpus := fixtureBody() +
		` jdbc:oracle:thin:admin/adminpw@oracle.internal:1521/XE ` +
		` {"client-secret": "0123456789abcdef"} ` +
		` LTAIabcdefghijklmnopqrstuvwxyz ` +
		` secretKey: "AKIDabcdefghijklmnopqrstuvwxyz012345" ` +
		` xoxb-123456789-abcdefghij ` +
		` SG.abcdefghij1234567890.ABCDEFGH1234567890 ` +
		` "sk_live_0123456789abcdefghijklmnopqrstuvwxyz" ` +
		` password: "supersecret12345" ` +
		` eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0TWs4Bc ` +
		strings.Repeat("[filler text with no keywords at all 0123456789] ", 600)
	if len(corpus) < 8192 {
		t.Fatal("corpus too small to exercise multiple windows")
	}
	limits := DefaultLimits()
	limits.ChunkBytes = 4096
	limits.ChunkOverlap = 512

	prefiltered := mustEngine(t, Config{Limits: limits})
	fullscan := mustEngine(t, Config{Limits: limits, DisablePrefilter: true})

	a := prefiltered.Scan(context.Background(), Body{Data: []byte(corpus)})
	b := fullscan.Scan(context.Background(), Body{Data: []byte(corpus)})
	if a.HasErrors() || b.HasErrors() {
		t.Fatalf("errors: %v / %v", a.Errors, b.Errors)
	}
	if fmt.Sprint(ids(a.Findings)) != fmt.Sprint(ids(b.Findings)) {
		t.Fatalf("prefilter changed recall:\nprefiltered=%v\nfull=%v", ids(a.Findings), ids(b.Findings))
	}
	if len(a.Findings) == 0 {
		t.Fatal("parity holds trivially: corpus matched nothing")
	}
}

func TestPrefilterCaseFoldingPolicy(t *testing.T) {
	e := mustEngine(t, Config{})
	// The keyword fold: an uppercase AKIA secret must select the
	// aws-access-key-id rule through the lowercase prefilter.
	sel := e.selectRules("THE KEY IS AKIAIOSFODNN7EXAMPLE")
	found := false
	for _, idx := range sel {
		if e.rules[idx].ID == "aws-access-key-id" {
			found = true
		}
	}
	if !found {
		t.Fatal("prefilter missed the cased AKIA token; recall would be lost")
	}
	// And a window with no keyword at all selects only the keyword-less
	// (full-scan) rules — every built-in declares keywords, so this is
	// empty for the default engine.
	if sel := e.selectRules("nothing to see here"); len(sel) != len(e.fullScan) {
		t.Fatalf("no-keyword window selected %d rules, want only the %d full-scan rules", len(sel), len(e.fullScan))
	}
}

func TestNoKeywordRuleFullScanPath(t *testing.T) {
	e := mustEngine(t, Config{CustomRules: []RuleSpec{{
		ID:       "uuidish",
		Name:     "UUID-like literal",
		Pattern:  `\b([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})\b`,
		Severity: "low",
		// No keywords: the rule must always take the full-scan path.
	}}})
	if len(e.fullScan) == 0 {
		t.Fatal("engine did not register any full-scan rule")
	}
	res := e.Scan(context.Background(), Body{Data: []byte("id: 01234567-89ab-cdef-0123-456789abcdef")})
	var hit bool
	for _, f := range res.Findings {
		if f.RuleID == "uuidish" && f.SecretValue() == "01234567-89ab-cdef-0123-456789abcdef" {
			hit = true
		}
	}
	if !hit {
		t.Fatalf("keyword-less rule missed a plain match: %v", ruleIDs(res.Findings))
	}
}

func TestDisabledBuiltinAndValueGroups(t *testing.T) {
	e := mustEngine(t, Config{DisableRules: []string{"aws-access-key-id"}})
	for _, r := range e.Rules() {
		if r.ID == "aws-access-key-id" {
			t.Fatal("disabled builtin still in effective rules")
		}
	}
	res := e.Scan(context.Background(), Body{Data: []byte("AKIAIOSFODNN7EXAMPLE")})
	if len(res.Findings) != 0 {
		t.Fatalf("disabled builtin still matched: %v", ruleIDs(res.Findings))
	}

	// value_group=1 vs 0 vs -1 on the same pattern.
	whole := mustEngine(t, Config{CustomRules: []RuleSpec{{ID: "vg0", Name: "V0", Pattern: `(tok-[0-9]{4})`, ValueGroup: 0}}})
	first := mustEngine(t, Config{CustomRules: []RuleSpec{{ID: "vg1", Name: "V1", Pattern: `(tok-[0-9]{4})`, ValueGroup: 1}}})
	last := mustEngine(t, Config{CustomRules: []RuleSpec{{ID: "vgm1", Name: "Vm1", Pattern: `(tok-)([0-9]{4})`, ValueGroup: -1}}})
	body := Body{Data: []byte("tok-1234")}
	if got := whole.Scan(context.Background(), body).Findings; len(got) != 1 || got[0].SecretValue() != "tok-1234" {
		t.Errorf("value_group 0: %+v", got)
	}
	if got := first.Scan(context.Background(), body).Findings; len(got) != 1 || got[0].SecretValue() != "tok-1234" {
		t.Errorf("value_group 1: %+v", got)
	}
	if got := last.Scan(context.Background(), body).Findings; len(got) != 1 || got[0].SecretValue() != "1234" {
		t.Errorf("value_group -1 (last non-empty): %+v", got)
	}
}

func ruleIDs(fs []Finding) []string {
	out := make([]string, 0, len(fs))
	for _, f := range fs {
		out = append(out, f.RuleID+"="+f.Redacted)
	}
	return out
}

// TestRaceConcurrentScan hammers one shared engine from many goroutines —
// run with go test -race it proves the snapshot is immutable.
func TestRaceConcurrentScan(t *testing.T) {
	e := mustEngine(t, Config{})
	body := fixtureBody()
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res := e.Scan(context.Background(), Body{
				URL:  fmt.Sprintf("https://%d.example.com/app.js", i),
				Data: []byte(body),
			})
			if res.HasErrors() {
				t.Errorf("errors in scan: %v", res.Errors)
			}
			if len(res.Findings) == 0 {
				t.Error("concurrent scan found nothing")
			}
		}()
	}
	wg.Wait()
}

func TestTruncatedSupersizedMatch(t *testing.T) {
	limits := DefaultLimits()
	limits.MaxMatchBytes = 64
	limits.MaxContextBytes = 64
	e := mustEngine(t, Config{Limits: limits, CustomRules: []RuleSpec{{
		ID: "blob", Name: "Blob", Pattern: `\b(start:[A-Za-z]+)\b`,
	}}})
	// Word-boundary-safe body: the 300-char run is one match, whose raw
	// value must be stored truncated to MaxMatchBytes.
	res := e.Scan(context.Background(), Body{Data: []byte("x start:" + strings.Repeat("v", 300) + " y")})
	if len(res.Findings) != 1 {
		t.Fatalf("findings: %v", ruleIDs(res.Findings))
	}
	if got := len(res.Findings[0].SecretValue()); got > 64 {
		t.Errorf("raw value kept %d bytes, want <= 64", got)
	}
	if len(res.Findings[0].Context) > 64 {
		t.Errorf("context kept %d bytes, want <= 64", len(res.Findings[0].Context))
	}
}

func ids(fs []Finding) []string {
	out := make([]string, 0, len(fs))
	for _, f := range fs {
		out = append(out, f.RuleID+"|"+f.SecretValue())
	}
	return out
}
