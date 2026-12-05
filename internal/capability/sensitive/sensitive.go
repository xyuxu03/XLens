package sensitive

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"github.com/xyuxu/xlens/internal/core/asset"
)

// Severity tiers for findings, mirroring the vulnerability severity ladder.
// The zero value is invalid; every rule resolves to one of these.
type Severity string

const (
	SeverityInfo     Severity = "info"
	SeverityLow      Severity = "low"
	SeverityMedium   Severity = "medium"
	SeverityHigh     Severity = "high"
	SeverityCritical Severity = "critical"
)

// DefaultSeverity applies when a rule spec leaves severity empty.
const DefaultSeverity = SeverityMedium

// Provider labels — the finding source recorded in Finding.Provider and in
// per-source ScanResult errors.
const (
	ProviderBuiltin = "builtin"
	ProviderCustom  = "custom"

	// ErrSourceEngine and ErrSourcePDF name the non-rule sources that can
	// appear in ScanResult.Errors.
	ErrSourceEngine = "engine"
	ErrSourcePDF    = "pdf"
)

// ValidSeverity reports whether s is one of the defined tiers.
func ValidSeverity(s string) bool {
	switch Severity(s) {
	case SeverityInfo, SeverityLow, SeverityMedium, SeverityHigh, SeverityCritical:
		return true
	}
	return false
}

// Body is one input document for the engine.
type Body struct {
	// URL is the asset the body was fetched from; recorded on every finding
	// as provenance. It is metadata only — never fetched from here.
	URL string
	// Data is the raw body bytes.
	Data []byte
	// ContentType is the declared Content-Type header of the body, used
	// (with extension and magic sniffing) to select the PDF path.
	ContentType string
}

// Finding is one detected secret candidate. The raw match is deliberately
// NOT an exported field: JSON-marshaling a Finding (e.g. into logs) can never
// leak the secret. Trusted internal consumers call SecretValue to retrieve
// the raw match for storage-side deduplication and manual triage; anything
// display-facing must use Redacted.
type Finding struct {
	RuleID   string `json:"rule_id"`
	RuleName string `json:"rule_name"`
	// Provider names the rule source: builtin | custom.
	Provider string `json:"provider"`
	Severity string `json:"severity"`
	// Confidence is the reuse of the extract secret-confidence ladder
	// (high = well-known format, medium = plausible, low = noise-prone).
	Confidence string `json:"confidence"`
	// FromURL is the asset the finding was mined from (Body.URL).
	FromURL string `json:"from_url"`
	// Redacted is the safe display form of the match.
	Redacted string `json:"redacted"`
	// Context is a bounded snippet around the match with every discovered
	// secret masked out of it.
	Context string `json:"context"`
	// EvidenceHash is the stable content-hash of (rule, secret): the same
	// secret found anywhere, at any later time, hashes identically, so the
	// future finding-state store can dedup on it without re-materializing
	// values.
	EvidenceHash string `json:"evidence_hash"`

	// value is the raw match, truncated to the engine's match limit. It is
	// intentionally unexported and absent from JSON.
	value string
}

// SecretValue returns the raw match. Trusted internal use only — persisting
// it requires the same care as storing the secret itself. The value is
// already byte-truncated to the engine's match limit.
func (f *Finding) SecretValue() string { return f.value }

// String renders a log-safe finding description. It must never include the
// raw match; use Redacted/Context instead (both are masked).
func (f *Finding) String() string {
	return f.RuleID + " " + f.Redacted + " @" + f.FromURL
}

// ScanResult is the engine's output for one body.
type ScanResult struct {
	// Findings are deduplicated by (rule, secret): the same secret seen in
	// several windows (including chunk overlaps) is reported once.
	Findings []Finding
	// Errors carries per-source errors and notes: a PDF parse failure, an
	// oversized body, a truncated scan or a canceled context. Sources are
	// ErrSourceEngine, ErrSourcePDF, ProviderBuiltin or ProviderCustom.
	// Errors never contain secret material.
	Errors []SourceError
}

// HasErrors reports whether scan produced source errors.
func (r ScanResult) HasErrors() bool { return len(r.Errors) > 0 }

// SourceError is one error or note tied to a source.
type SourceError struct {
	Source string `json:"source"`
	Err    string `json:"error"`
}

// ContentHash returns the sha256 content hash of a body — the shared helper
// for future plaintext-dedup (finding-state store keying, repeated-URL short
// circuits). It never depends on secrets; it is general-capability metadata.
func ContentHash(data []byte) string {
	return domainHash("xlens.content.v1", data)
}

// EvidenceHash returns the stable evidence hash for one (ruleID, secret)
// pair. Exported so persistence-side dedup reproduces the same value the
// engine already embedded in Finding.EvidenceHash.
func EvidenceHash(ruleID, secret string) string {
	return domainHash("xlens.evidence.v1", []byte(ruleID+"\x00"+secret))
}

// domainHash is a domain-separated sha256; the version prefix keeps content
// and evidence hashes from ever colliding with each other or with other
// hash uses in the platform.
func domainHash(domain string, data []byte) string {
	h := sha256.New()
	h.Write([]byte(domain))
	h.Write([]byte{0})
	h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}

// Redact returns the safe display form of a secret. It mirrors the
// platform-wide masking policy (asset.MaskSecretValue) so the console, logs
// and reports all render the same shape: short values collapse to stars;
// longer values keep a fixed prefix/suffix around a mask fill.
func Redact(secret string) string {
	return asset.MaskSecretValue(secret)
}

// maskSecrets replaces every occurrence of each secret in text with its
// redacted form. Secrets are applied longest-first so a longer secret that
// contains a shorter one masks cleanly. Secrets below two runes are ignored
// (masking "x" everywhere would shred snippets without hiding anything).
func maskSecrets(text string, secrets [][]byte) string {
	if len(text) == 0 || len(secrets) == 0 {
		return text
	}
	sorted := make([][]byte, len(secrets))
	copy(sorted, secrets)
	// insertion sort, longest first — n is tiny (findings count)
	for i := 1; i < len(sorted); i++ {
		for j := i; j > 0 && len(sorted[j]) > len(sorted[j-1]); j-- {
			sorted[j], sorted[j-1] = sorted[j-1], sorted[j]
		}
	}
	out := text
	for _, s := range sorted {
		if len(s) < 2 {
			continue
		}
		r := Redact(string(s))
		if r == string(s) {
			// Defensive: a redaction that returns the input unchanged must
			// never be treated as a mask.
			r = "******"
		}
		out = strings.ReplaceAll(out, string(s), r)
	}
	return out
}
