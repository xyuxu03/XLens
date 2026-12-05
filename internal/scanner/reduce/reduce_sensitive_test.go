package reduce

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
)

// TestSecretReducerSensitiveProvenance pins the sensitive_scan reuse of the
// Secret reducer: RuleID as Kind, the RAW secret as the trusted internal
// Value, provenance attrs, and the Content evidence struct mapped onto the
// finding (the merger persists the blob; the body never lands in attrs).
func TestSecretReducerSensitiveProvenance(t *testing.T) {
	body := []byte("api_key = AKIAIOSFODNN7EXAMPLE")
	findings := Secret(capability.SecretResult{
		Kind:           "aws-access-key-id",
		Value:          "AKIAIOSFODNN7EXAMPLE",
		From:           "https://app.example.com/admin",
		Context:        "api_key = AKIAâ¦N7EX",
		Risk:           "high",
		Source:         "sensitive_scan",
		RuleID:         "aws-access-key-id",
		Severity:       "high",
		EvidenceHash:   "evh-123",
		BodyHash:       "", // derived from Content when absent
		DetectorSource: "builtin",
		Content: &capability.ContentEvidence{
			Hash:        asset.ContentHash(body),
			ContentType: "text/html",
			Body:        body,
		},
	})
	require.Len(t, findings, 1)
	f := findings[0]
	require.Equal(t, asset.TypeSecret, f.Type)
	require.Equal(t, "AKIAIOSFODNN7EXAMPLE", f.Value)
	require.Equal(t, "sensitive_scan", f.Source)
	require.Equal(t, "aws-access-key-id", f.Attrs["kind"])
	require.Equal(t, "aws-access-key-id", f.Attrs["rule_id"])
	require.Equal(t, "high", f.Attrs["severity"])
	require.Equal(t, "high", f.Attrs["risk"])
	require.Equal(t, "builtin", f.Attrs["detector_source"])
	require.Equal(t, "evh-123", f.Attrs["evidence_hash"])
	require.Equal(t, asset.ContentHash(body), f.Attrs["body_hash"])
	require.NotNil(t, f.Content)
	require.Equal(t, asset.ContentHash(body), f.Content.Hash)
	require.Equal(t, "text/html", f.Content.ContentType)
	require.Equal(t, body, f.Content.Body)
	// The raw body must never leak into attrs (persisted JSON): every
	// attr value is stringified and checked against the raw secret.
	for k, v := range f.Attrs {
		require.NotContains(t, fmt.Sprintf("%v", v), "AKIAIOSFODNN7EXAMPLE", "attr %s carries the raw secret", k)
	}
	require.Len(t, f.Relations, 1)
	require.Equal(t, asset.RelBelongsTo, f.Relations[0].Relation)
}

// TestSecretReducerAPIExtractUnchanged: the legacy api_extract path keeps
// its exact previous behavior — source "js", no new attrs, no content.
func TestSecretReducerAPIExtractUnchanged(t *testing.T) {
	findings := Secret(capability.SecretResult{
		Kind: "jwt", Value: "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.sig",
		From: "https://app.example.com/app.js", Context: "token: eyâ¦sig",
		Confidence: "high", Risk: "medium",
	})
	require.Len(t, findings, 1)
	f := findings[0]
	require.Equal(t, "js", f.Source)
	require.Nil(t, f.Content)
	for _, k := range []string{"rule_id", "severity", "evidence_hash", "body_hash", "detector_source"} {
		require.NotContains(t, f.Attrs, k)
	}
}

// TestSecretReducerSensitiveHashFallback: an evidence body without an
// explicit hash gets the content hash computed, and body_hash follows.
func TestSecretReducerSensitiveHashFallback(t *testing.T) {
	body := []byte("password=hunter2")
	findings := Secret(capability.SecretResult{
		Kind: "password-field", Value: "hunter2", From: "https://a.example.com/",
		Source: "sensitive_scan", RuleID: "password-field",
		Content: &capability.ContentEvidence{ContentType: "text/html", Body: body},
	})
	require.Len(t, findings, 1)
	require.Equal(t, asset.ContentHash(body), findings[0].Attrs["body_hash"])
	require.Equal(t, asset.ContentHash(body), findings[0].Content.Hash)
}
