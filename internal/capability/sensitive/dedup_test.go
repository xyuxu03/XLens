package sensitive

import (
	"context"
	"testing"
)

// TestDedupSameSecretAndCrossScanEvidence: the same secret appearing twice
// (in different windows or twice in one window) yields exactly one finding;
// the same secret found in two DIFFERENT bodies hashes identically, which is
// what the future finding-state store dedups on.
func TestDedupSameSecretAndCrossScanEvidence(t *testing.T) {
	e := mustEngine(t, Config{})
	secret := "AKIAIOSFODNN7EXAMPLE"
	twice := "first " + secret + " mid content... " + secret + " last"
	res := e.Scan(context.Background(), Body{URL: "https://x.example.com/a.js", Data: []byte(twice)})
	n, hash := 0, ""
	for _, f := range res.Findings {
		if f.RuleID == "aws-access-key-id" {
			n++
			hash = f.EvidenceHash
		}
	}
	if n != 1 {
		t.Fatalf("same secret reported %d times, want 1 (dedup by rule+value)", n)
	}
	if hash != EvidenceHash("aws-access-key-id", secret) {
		t.Fatalf("evidence hash %q does not match the shared helper", hash)
	}

	// The same secret in a different body evidence-hashes identically.
	other := e.Scan(context.Background(), Body{URL: "https://y.example.com/b.js", Data: []byte("x " + secret + " y")})
	for _, f := range other.Findings {
		if f.RuleID == "aws-access-key-id" && f.EvidenceHash != hash {
			t.Fatalf("cross-scan evidence hash drifted: %q vs %q", f.EvidenceHash, hash)
		}
	}
}
