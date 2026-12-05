package capability

import "context"

// ExtractQuery is the api_extract capability input: webapp origins to probe
// for specs plus the crawl records to mine.
type ExtractQuery struct {
	Origins []string
	// Sites are live web roots to fetch directly (HTML + inline/external JS)
	// before mining. This makes JS/API extraction independent of crawl: a
	// quick scan or a crawler miss no longer yields an empty endpoint set.
	Sites   []string
	Records []ExtractRecord
	// Gates mirror the policy extract options (GraphQL introspection is off
	// by default, architecture §9).
	OpenAPI  bool
	GraphQL  bool
	JS       bool
	Forms    bool
	Response bool
	// Secrets additionally mines secret candidates (keys/tokens/internal
	// URLs) from the fetched JS bodies.
	Secrets bool
	// Proxy is the effective outbound proxy URL for the job (ADR 0008). The
	// exec layer points it at the per-policy guard proxy, so every fetch —
	// including redirect hops — is scope/egress enforced (audit P0-2).
	Proxy string
	// Headers is the project/scan auth material (incl. the Cookie header);
	// applied to every spec/JS fetch so authenticated targets expose their
	// API documents (批次 A1: previously these fetches ran unauthenticated
	// and silently 401'd behind session-protected origins).
	Headers map[string]string
}

// ExtractRecord is one crawl observation handed to the extractor.
type ExtractRecord struct {
	URL        string      `json:"url"`
	Method     string      `json:"method,omitempty"`
	StatusCode int         `json:"status_code,omitempty"`
	Forms      []CrawlForm `json:"forms,omitempty"`
}

// ExtractParam is one endpoint parameter.
type ExtractParam struct {
	Name string `json:"name"`
	In   string `json:"in,omitempty"` // query|path|body|header|response
	Type string `json:"type,omitempty"`
}

// ExtractCandidate is the unified extractor output (ADR 0004 / §9).
type ExtractCandidate struct {
	Method      string         `json:"method"`
	URL         string         `json:"url"`
	Params      []ExtractParam `json:"params,omitempty"`
	ContentType string         `json:"content_type,omitempty"`
	StatusCode  int            `json:"status_code,omitempty"`
	Source      string         `json:"source"`     // openapi|graphql|katana|js|form|response
	Confidence  string         `json:"confidence"` // authoritative|candidate|weak
	From        string         `json:"from,omitempty"`
}

// JSDocumentResult is one JavaScript response fetched by api_extract. Body is
// the raw response bytes and BodyHash is its lowercase SHA-256 digest. Body is
// intentionally excluded from JSON: the reducer attaches it to FindingContent
// so the normal merger persists it in the shared content_blob store.
type JSDocumentResult struct {
	URL         string   `json:"url"`
	ContentType string   `json:"content_type,omitempty"`
	StatusCode  int      `json:"status_code,omitempty"`
	BodyHash    string   `json:"body_hash"`
	Size        int      `json:"size"`
	Body        []byte   `json:"-"`
	Diagnostics []string `json:"diagnostics,omitempty"`
	// Parser coverage counts are deterministic metadata, not guesses about
	// dynamic expressions. DynamicCalls records calls deliberately not mined.
	StaticCalls  int `json:"static_calls,omitempty"`
	DynamicCalls int `json:"dynamic_calls,omitempty"`
	Candidates   int `json:"candidates,omitempty"`
}

// ContentEvidence is the optional raw-evidence payload attached to a
// finding (the sensitive scan's page body). It is an in-memory-only field:
// the merger persists it into the shared content_blob store and strips it
// from the persisted asset/observation JSON — assets carry body_hash only.
type ContentEvidence struct {
	// Hash is the lowercase SHA-256 hex digest of Body.
	Hash string
	// ContentType is the fetch-time content type (PDF magic included).
	ContentType string
	// Body is the RAW evidence bytes (never a lossy string conversion).
	Body []byte
}

// SecretResult is one mined secret: Kind names the rule (aws-access-key-id,
// private-key-block, jwt, internal-url…), Value is the raw match, From is
// the asset URL it was mined from, Context the surrounding snippet.
type SecretResult struct {
	Kind    string `json:"kind"`
	Value   string `json:"value"`
	From    string `json:"from,omitempty"`
	Context string `json:"context,omitempty"`
	// Confidence/Risk annotate the candidate (high|medium|low); see extract.
	Confidence string `json:"confidence,omitempty"`
	Risk       string `json:"risk,omitempty"`

	// --- sensitive_scan provenance (empty on the api_extract path) ---
	// Source overrides the reducer's source label ("sensitive_scan").
	Source string `json:"source,omitempty"`
	// RuleID repeats Kind for the sensitive path (attrs["rule_id"]).
	RuleID string `json:"rule_id,omitempty"`
	// Severity is the rule's severity tier (info..critical).
	Severity string `json:"severity,omitempty"`
	// EvidenceHash is the stable content-hash of (rule, secret).
	EvidenceHash string `json:"evidence_hash,omitempty"`
	// BodyHash is the SHA-256 of the evidence body (content_blob key).
	BodyHash string `json:"body_hash,omitempty"`
	// DetectorSource names the rule provider (builtin | custom).
	DetectorSource string `json:"detector_source,omitempty"`
	// Content carries the raw page body evidence for the blob store.
	Content *ContentEvidence `json:"-"`
}

// DomainResult is one subdomain candidate mined from JS/HTML bodies (the
// XLens equivalent of ARL's WebInfoHunter domain extraction). The Host is a
// fully-qualified subdomain discovered in page/JS content; From is the asset
// URL it was mined from. These are fed back into the resolve stage via a
// feedback edge, growing the asset graph beyond passive sources + brute.
type DomainResult struct {
	Host string `json:"host"`
	From string `json:"from,omitempty"`
}

// APIExtractor mines endpoint/API candidates (M6 extractor registry) and,
// when the query gates secrets on, secret candidates from the same bodies.
// Domain candidates are always mined alongside (JS subdomain harvesting).
// Every fetched JavaScript response is also emitted as a document result;
// endpoint/secret/domain mining consumes those same bytes without refetching.
type APIExtractor interface {
	Extract(ctx context.Context, q ExtractQuery, endpoints func(ExtractCandidate) error, secrets func(SecretResult) error, domains func(DomainResult) error, documents func(JSDocumentResult) error) error
}
