package capability

import (
	"context"
	"time"
)

// FuzzQuery is the input for in-process directory/content fuzzing. Roots are
// the live web origins to fuzz; Words provides the path candidates (the
// platform "web-dir" dictionary; empty falls back to the adapter default).
type FuzzQuery struct {
	Roots      []string
	Words      []string // candidate paths (no leading slash)
	Extensions string   // comma-separated extensions appended to candidates (e.g. ".php,.bak")
	Method     string   // GET (default) or POST
	Headers    map[string]string
	Rate       int           // threads per root
	MaxTime    time.Duration // per-root wall-clock cap
	Timeout    time.Duration // job-level cap (executed per root)
	Proxy      string        // outbound proxy URL (http/socks5)
}

// FuzzResult is one matched path. StatusCode/Length/Words/Lines carry the
// response metrics; the URL is the full matched URL.
type FuzzResult struct {
	URL              string
	StatusCode       int
	ContentLength    int64
	ContentWords     int64
	ContentLines     int64
	ContentType      string
	RedirectLocation string
}

// WebFuzzer fuzzes web paths against live origins (in-process implementation,
// same shape as the other capability adapters).
type WebFuzzer interface {
	Fuzz(ctx context.Context, q FuzzQuery, emit func(FuzzResult) error) error
}
