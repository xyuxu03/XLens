package capability

import (
	"context"
	"time"
)

// The brute capability (weak-password credential brute, praetorian-inc/brutus
// engine) attacks fingerprinted network services with the platform
// "weak-password" dictionary. It is a terminal consumer: confirmed hits
// reduce straight to credential findings (asset.TypeSecret).

// BruteTarget is one service to brute-force. Service is the fingerprintx
// service/protocol name (e.g. "ssh", "mysql", "postgresql", "http") that the
// adapter maps onto the engine's protocol plugin.
type BruteTarget struct {
	Host    string
	Port    int
	Service string
}

// BruteQuery is the input for the credential brute capability. Usernames/
// Passwords ride the query only for tests and direct callers; the wired
// adapter loads (and caches) the platform weak-password dictionary from its
// CredentialSource instead, so console edits apply to the next job.
type BruteQuery struct {
	Targets []BruteTarget
	// Usernames/Passwords override the dictionary when both are non-empty.
	Usernames []string
	Passwords []string
	// Timeout is the per-credential attempt timeout (the adapter clamps it to
	// its engine default ceiling; the per-target wall clock is the job ctx).
	Timeout time.Duration
	// Threads is the per-target worker count inside the engine.
	Threads int
	// RateLimit caps requests per second per target (0 = engine default).
	RateLimit float64
	// MaxAttempts caps password attempts per username (account-lockout
	// protection; 0 = engine default).
	MaxAttempts int
	// StopOnSuccess stops the remaining attempts for a target after the first
	// valid credential.
	StopOnSuccess bool
	// Proxy routes engine traffic through a socks5 outbound proxy (ADR 0008).
	Proxy string
}

// BruteResult is one confirmed credential hit. Host/Port/Service identify the
// attacked service (Service is the fingerprintx name from the target); the
// Banner (when captured) helps the operator understand what they logged into.
type BruteResult struct {
	Host     string
	Port     int
	Service  string
	Username string
	Password string
	Banner   string
	Duration time.Duration
}

// CredentialBruter brute-forces services with the weak-password dictionary.
// Configured reports whether the dictionary currently yields at least one
// username AND password (same pattern as the web fuzzer's Configured): an
// empty dictionary means the stage skips naturally instead of failing.
type CredentialBruter interface {
	Brute(ctx context.Context, q BruteQuery, emit func(BruteResult) error) error
	Configured() bool
}
