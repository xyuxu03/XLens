package capability

import (
	"context"
	"net/http"
	"time"
)

// WildcardVerdict is a precomputed wildcard (泛解析) judgement for a domain.
// Wildcard zones make CNAME-based takeover conclusions unreliable, so the
// takeover capability skips probing and reports a wildcard status instead.
type WildcardVerdict struct {
	Wildcard bool
	Reason   string
}

// WildcardHook lazily computes a WildcardVerdict (e.g. via the dnsx
// wildcard probe) for domains whose resolve record carried no verdict.
type WildcardHook func(ctx context.Context, domain string) (WildcardVerdict, error)

// TakeoverQuery is one subdomain-takeover check. The client is REQUIRED and
// must be the job-scoped guarded client built by the executor: this package
// never dials on its own and never applies scope/egress policy itself.
// Auth material (project Cookie/Authorization) is deliberately absent —
// takeover probes must stay unauthenticated.
type TakeoverQuery struct {
	// Domain is the ORIGINAL (sub)domain being checked; takeover probes
	// request it (providers route by Host). CNAME only selects rules.
	Domain string
	// CNAME is the CNAME target as resolved by the resolve stage.
	CNAME string
	// Wildcard carries the precomputed verdict from ResolveRecord.Wildcard
	// when the resolve stage evaluated the zone.
	Wildcard *WildcardVerdict
	// WildcardHook lazily resolves the verdict when Wildcard is nil.
	WildcardHook WildcardHook
	// Client performs every probe (guarded transport + redirect checks).
	Client *http.Client
	// RequestTimeout bounds a single probe request when > 0.
	RequestTimeout time.Duration
	// MaxBodyBytes caps how much of each response body is read (0 = adapter
	// default).
	MaxBodyBytes int64
}

// TakeoverFinding is a confirmed takeover candidate.
type TakeoverFinding struct {
	Domain      string
	CNAME       string
	Provider    string
	Rule        string
	Severity    string // high|medium|low
	Confidence  string // high|medium|low
	Evidence    []string
	MatchedURL  string
	StatusCode  int
	ContentType string
}

// TakeoverResult mirrors the adapter outcome. Only Status "confirmed"
// carries a Finding; "not_vulnerable" is a checked-and-clean answer,
// "inconclusive" means probing failed (never report it), "wildcard_zone"
// means probing was skipped for a wildcarded zone.
type TakeoverResult struct {
	Status string // confirmed | not_vulnerable | inconclusive | wildcard_zone
	Reason string
	// WildcardState records whether the wildcard filter actually ran:
	// none | verified | failed | wildcard.
	WildcardState string
	Finding       *TakeoverFinding
	Err           string
}

// TakeoverDetector evaluates one takeover check per call.
type TakeoverDetector interface {
	Detect(ctx context.Context, q TakeoverQuery) (TakeoverResult, error)
}
