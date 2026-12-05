package capability

import (
	"context"
	"net/http"
	"time"
)

// URLHistoryQuery collects historical URLs for one domain from public
// archives (Wayback / AlienVault OTX by default; Common Crawl stays an
// explicit configuration decision). The client is REQUIRED and must be the
// job-scoped public-intel client built by the executor: archive APIs are
// public internet, so the PROJECT scope must never be applied to them —
// the client enforces the public-only egress boundary instead.
type URLHistoryQuery struct {
	// Domain is one original target-set domain/host. Executors must NOT
	// fan out over brute/resolved subdomains — one archive query per
	// original target keeps public-source traffic bounded.
	Domain string
	// IncludeSubdomains widens archive queries to subdomains of Domain
	// (server-side) and relaxes the output filter accordingly.
	IncludeSubdomains bool
	// LimitPerSource / TotalLimit / MaxPages bound the collection; zero
	// uses the adapter's built-in defaults.
	LimitPerSource int
	TotalLimit     int
	MaxPages       int
	// Client performs every archive request.
	Client *http.Client
	// MaxBodyBytes caps each archive response body (0 = adapter default).
	MaxBodyBytes int64
	// PageDelay pauses between paginated requests of one source.
	PageDelay time.Duration
}

// URLHistoryRecord is one archived URL observation.
type URLHistoryRecord struct {
	Original   string
	Normalized string
	Host       string
	// Source is the archive name (wayback, alienvault-otx, …).
	Source string
	// Timestamp / Status / MimeType carry whatever the API provides.
	Timestamp string
	Status    string
	MimeType  string
}

// URLHistorySource queries public archives for one domain.
type URLHistorySource interface {
	Fetch(ctx context.Context, q URLHistoryQuery, emit func(URLHistoryRecord) error) error
}
