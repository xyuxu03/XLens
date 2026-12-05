package capability

import (
	"context"
	"net/http"
)

// SensitiveBody is one fetched page/PDF body handed to the detection engine.
type SensitiveBody struct {
	URL string
	// ContentType is the fetch-time Content-Type (extension + magic-sniff
	// aware on the fetch side) used to select the PDF path.
	ContentType string
	Data        []byte
}

// SensitiveSourceError is a per-source engine note (oversized body, PDF
// parse failure, truncation, cancellation). Sources are engine | pdf |
// builtin | custom. Errors never contain secret material.
type SensitiveSourceError struct {
	Source string
	Err    string
}

// SensitiveFinding is one detected secret candidate in capability form. The
// raw match rides in SecretValue — it is trusted internal data that only the
// storage path may persist (viewer layers use Redacted).
type SensitiveFinding struct {
	RuleID     string
	RuleName   string
	Provider   string // builtin | custom
	Severity   string
	Confidence string
	FromURL    string
	Redacted   string
	Context    string
	// EvidenceHash is the stable content-hash of (rule, secret).
	EvidenceHash string
	// SecretValue is the raw match (already byte-truncated by the engine).
	SecretValue string
}

// SensitiveScanResult is the engine output for one body.
type SensitiveScanResult struct {
	Findings []SensitiveFinding
	Errors   []SensitiveSourceError
}

// SensitiveEngine is the immutable detection snapshot seam. Safe for
// concurrent Scan calls.
type SensitiveEngine interface {
	ScanSensitive(ctx context.Context, body SensitiveBody) SensitiveScanResult
}

// SensitiveEngineProvider resolves the per-scan detection snapshot. The
// executor calls it ONCE per job: rule changes take effect on the next job,
// never mid-job (the snapshot is immutable).
type SensitiveEngineProvider interface {
	// EngineForScan resolves the scan's project and returns its snapshot.
	EngineForScan(ctx context.Context, scanID string) (SensitiveEngine, error)
}

// SensitiveFetchRequest is one guarded page fetch for secret mining.
type SensitiveFetchRequest struct {
	URL string
	// Headers carries the project/scan auth material (incl. Cookie) —
	// sensitive content usually sits behind authentication.
	Headers      map[string]string
	MaxBodyBytes int64
	AcceptPDF    bool
}

// SensitiveFetchResponse is the fetched body plus provenance.
type SensitiveFetchResponse struct {
	URL         string
	FinalURL    string
	StatusCode  int
	ContentType string
	Body        []byte
	Truncated   bool
}

// SensitiveFetcher performs caller-guarded GET requests (no dialer, no
// default client, no egress guard of its own — the executor builds it on
// the job-scoped guarded client).
type SensitiveFetcher interface {
	Fetch(ctx context.Context, req SensitiveFetchRequest) (SensitiveFetchResponse, error)
}

// SensitiveFetcherFactory binds a fetcher to a per-job guarded client.
type SensitiveFetcherFactory interface {
	NewFetcher(client *http.Client, maxBodyBytes int64, acceptPDF bool) (SensitiveFetcher, error)
}

// SensitiveQuery carries the tunable budgets for one sensitive-scan job.
// The detection rules themselves are NOT a query field: they come from the
// per-project engine snapshot via the provider.
type SensitiveQuery struct {
	// MaxBodyBytes caps the fetch and the engine body budget; 0 uses the
	// detection-core defaults (8 MiB, internal/capability/sensitive).
	MaxBodyBytes int64
	// AcceptPDF enables the PDF text-extraction path.
	AcceptPDF bool
}
