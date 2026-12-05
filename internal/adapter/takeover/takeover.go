// Package takeover implements the core of CNAME-based subdomain takeover
// detection. Given a domain, the CNAME target it resolves to, and a set of
// provider rules, it first narrows the problem to candidate rules whose
// CNAME suffix matches, and then requires positive HTTP evidence before it
// will ever report "confirmed". A CNAME match alone is never a finding.
//
// The package is deliberately standalone so it can be unit-tested without
// network access and later wired into an XLens capability:
//
//   - Input (Detect): domain + CNAME (caller-resolved; this package never
//     performs DNS lookups), plus optional explicit probe URLs and an
//     optional wildcard verdict. Default probes request the ORIGINAL
//     domain (http(s)://<Domain>): takeover-relevant responses are routed
//     by the Host header, so lost.example.com must be requested even when
//     its CNAME is user.github.io. The CNAME target is only used to
//     select candidate rules; Input.URLs overrides the derivation (e.g.
//     to probe the CNAME host itself, or a test double).
//   - HTTP: every request goes through the *http.Client injected via
//     Config.Client; timeouts, transport and redirect policy are the
//     caller's responsibility (Config.RequestTimeout / Config.CheckRedirect
//     are applied per request on top of the injected client). This package
//     never dials on its own and never applies XLens scope/egress policy —
//     the injected transport must enforce that.
//   - Output: *Result with Status confirmed / not_vulnerable /
//     inconclusive / wildcard_zone. "confirmed" requires both a CNAME rule
//     match and matching HTTP evidence. Transport failures are reported as
//     StatusInconclusive (never as "not vulnerable"); a cancelled context
//     is returned as an error. When every successful probe response was
//     body-truncated at MaxBodyBytes and no evidence matched, the result is
//     inconclusive too — the unread tail could hold the fingerprint.
//     Result.WildcardState records whether the wildcard (泛解析)
//     false-positive filter actually ran.
//
// Request headers passed via Config.Headers (e.g. authorisation tokens) are
// sent with probes but never copied into results, logs or evidence strings.
package takeover

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"

	"net"
	"net/http"
	"time"
)

// Status is the outcome of a takeover check for a single domain.
type Status string

const (
	// StatusConfirmed: a CNAME rule matched AND positive HTTP evidence
	// matched. Finding is set.
	StatusConfirmed Status = "confirmed"
	// StatusNotVulnerable: no rule matched the CNAME, or candidate rules
	// existed but the observed HTTP responses carried no takeover
	// evidence. This is a real "checked and clean" answer.
	StatusNotVulnerable Status = "not_vulnerable"
	// StatusInconclusive: candidate rules existed but probing failed
	// (transport error, body read error, no usable URLs). Treat as
	// "unknown", never as "safe".
	StatusInconclusive Status = "inconclusive"
	// StatusWildcard: the zone was judged wildcarded (via hook or
	// precomputed input), so CNAME-based conclusions would be
	// unreliable; probing was skipped.
	StatusWildcard Status = "wildcard_zone"
)

// Severity rates the impact of a confirmed takeover.
type Severity string

const (
	SevHigh   Severity = "high"
	SevMedium Severity = "medium"
	SevLow    Severity = "low"
)

// Confidence rates how strongly the HTTP evidence indicates a claimable
// service (as opposed to an ordinary 404 page).
type Confidence string

const (
	ConfHigh   Confidence = "high"
	ConfMedium Confidence = "medium"
	ConfLow    Confidence = "low"
)

// WildcardResult is the verdict of a wildcard (wildcard DNS /泛解析) check.
type WildcardResult struct {
	Wildcard bool
	// Reason briefly explains why the verdict was reached, e.g.
	// "random subdomain resolved to 1.2.3.4". Reported on the Result.
	Reason string
}

// WildcardState records how the wildcard (泛解析) false-positive filter was
// applied to a result. Takeover conclusions are only wildcard-filtered when
// the state is verified; failed and none mean the filter did not run, so a
// confirmed result under those states carries a higher false-positive risk
// and callers should treat it accordingly.
type WildcardState string

const (
	// WildcardNone: no hook configured and no precomputed verdict — the
	// wildcard filter never ran.
	WildcardNone WildcardState = "none"
	// WildcardVerified: a hook or precomputed verdict ran and reported
	// the zone as not wildcarded.
	WildcardVerified WildcardState = "verified"
	// WildcardFailed: the hook was configured but errored; the filter
	// did NOT run. Results are still reported, but explicitly flagged —
	// they must never be treated as wildcard-filtered.
	WildcardFailed WildcardState = "failed"
	// WildcardZone: the zone was judged wildcarded and probing skipped.
	WildcardZone WildcardState = "wildcard"
)

// WildcardHook lets the caller inject wildcard detection. It receives the
// domain being checked. If it returns an error the detector logs the error
// and continues probing (wildcard filtering is an FP-reduction aid, not a
// gate); a returned verdict always wins over the hook input field order
// described in Input.
type WildcardHook func(ctx context.Context, domain string) (WildcardResult, error)

// Input describes one takeover check.
type Input struct {
	// Domain is the (sub)domain being checked, e.g. "lost.example.com".
	Domain string
	// CNAME is the CNAME target of Domain as resolved by the caller. It
	// is used ONLY to select candidate rules — the probes themselves
	// target the original Domain, because providers route responses by
	// the Host header. Empty means "no CNAME" and yields a definitive
	// not_vulnerable result without any HTTP traffic. A full URL is
	// accepted and its host part is used.
	CNAME string
	// URLs optionally overrides the derived probe URLs (absolute
	// http/https URLs). The derived defaults are scheme://Domain; use
	// this to probe the CNAME host itself or a test double.
	URLs []string
	// Wildcard optionally carries a precomputed wildcard verdict; when
	// set it takes precedence over Config.WildcardHook.
	Wildcard *WildcardResult
}

// Attempt records how one candidate rule fared against one probe URL,
// redacted: it never contains request headers.
type Attempt struct {
	Provider      string
	Rule          string
	URL           string // requested URL
	FinalURL      string // URL after redirects, when known
	StatusCode    int
	ContentType   string
	Evidence      []string // matched fingerprints (set when Matched)
	TruncatedBody bool     // body was cut at MaxBodyBytes
	Matched       bool
	Err           string // transport/read error, empty on success
}

// Finding is a confirmed takeover candidate.
type Finding struct {
	Domain      string
	CNAME       string
	Provider    string
	Rule        string
	Severity    Severity
	Confidence  Confidence
	Evidence    []string
	MatchedURL  string // URL whose response provided the evidence
	StatusCode  int
	ContentType string
}

// Result is the full outcome of one Detect call.
type Result struct {
	Domain string
	CNAME  string
	Status Status
	// WildcardState records whether the wildcard false-positive filter
	// actually ran for this check (see WildcardState).
	WildcardState WildcardState
	// Reason explains the status in one line. It is empty for confirmed
	// results unless the wildcard filter failed (see WildcardState).
	Reason   string
	Finding  *Finding
	Attempts []Attempt
	// Err is set only when Status == StatusInconclusive and carries the
	// reason probing could not produce a decisive answer.
	Err error
}

// Config configures a Detector. Client is required; everything else has a
// safe default.
type Config struct {
	// Client performs every probe request. It must be non-nil and must
	// already carry production hardening (transport-level dial/TLS
	// timeouts) plus any XLens scope/egress guard on its Transport.
	// This package never constructs a fallback client, so an untyped
	// "no timeout" client can never appear here by accident.
	Client *http.Client
	// Headers are sent with every probe (e.g. auth for a tested edge).
	// Values are never echoed back in results or evidence.
	Headers map[string]string
	// Schemes used when deriving probe URLs from the CNAME.
	// Default: {"https", "http"}.
	Schemes []string
	// RequestTimeout bounds a single probe request when > 0 (applied as
	// the cloned client's Timeout and a per-request context deadline).
	// The caller's context always governs the overall budget.
	RequestTimeout time.Duration
	// MaxBodyBytes caps how much of each response body is read.
	// Default: 512 KiB. Larger bodies are truncated, not rejected.
	MaxBodyBytes int64
	// CheckRedirect overrides the redirect policy for every probe. When
	// nil the injected client's own policy applies.
	CheckRedirect func(req *http.Request, via []*http.Request) error
	// WildcardHook is consulted (when Input.Wildcard is nil) before
	// probing. Nil means no wildcard check.
	WildcardHook WildcardHook
	// Rules to evaluate. Empty/nil means DefaultRules(). Extra rules can
	// be appended or the whole list replaced; see ParseRulesJSON.
	Rules []Rule
	// Log receives diagnostics (wildcard hook failures, dropped URLs).
	// Nil falls back to slog.Default().
	Log *slog.Logger
}

// Detector evaluates domains against provider rules.
type Detector struct {
	cfg  Config
	rule []compiledRule
	log  *slog.Logger
}

// New validates the configuration and returns a Detector. It fails fast on
// a missing client or an invalid rule so misconfiguration can never degrade
// into silent "not vulnerable" answers.
func New(cfg Config) (*Detector, error) {
	if cfg.Client == nil {
		return nil, errors.New("takeover: Config.Client is required (inject a hardened, scope-guarded *http.Client)")
	}
	rules := cfg.Rules
	if len(rules) == 0 {
		rules = DefaultRules()
	}
	compiled, err := compileRules(rules)
	if err != nil {
		return nil, fmt.Errorf("takeover: %w", err)
	}
	if len(cfg.Schemes) == 0 {
		cfg.Schemes = []string{"https", "http"}
	}
	if cfg.MaxBodyBytes <= 0 {
		cfg.MaxBodyBytes = 512 << 10
	}
	log := cfg.Log
	if log == nil {
		log = slog.Default()
	}
	return &Detector{cfg: cfg, rule: compiled, log: log}, nil
}

// Detect runs the check for one domain.
//
// Flow: optional wildcard verdict → CNAME rule candidates → HTTP probes
// (deduplicated by URL) → evidence evaluation. It returns (nil, err) only
// for a cancelled/expired context or an invalid Input; every other outcome,
// including failed probes, is reported through Result.Status.
func (d *Detector) Detect(ctx context.Context, in Input) (*Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("takeover: %w", err)
	}
	domain := normalizeHost(in.Domain)
	if domain == "" {
		return nil, errors.New("takeover: Input.Domain is required")
	}
	cname := normalizeHost(in.CNAME)
	res := &Result{Domain: domain, CNAME: cname}

	if cname == "" {
		res.Status = StatusNotVulnerable
		res.Reason = "no CNAME record"
		return res, nil
	}

	wcState, wc := d.wildcardCheck(ctx, in)
	res.WildcardState = wcState
	if wc != nil && wc.Wildcard {
		res.Status = StatusWildcard
		res.Reason = wc.Reason
		if res.Reason == "" {
			res.Reason = "wildcard zone detected; takeover check skipped"
		}
		return res, nil
	}

	candidates := d.matchCandidates(cname)
	if len(candidates) == 0 {
		res.Status = StatusNotVulnerable
		res.Reason = fmt.Sprintf("no rule matches CNAME %q", cname)
		return res, nil
	}

	// Probes target the ORIGINAL domain: providers route takeover-
	// relevant responses by the Host header, so the CNAME target alone
	// may answer differently (or not at all).
	probes := d.probeAll(ctx, probeURLs(d.cfg.Schemes, domain, in.URLs, d.log))
	if ctx.Err() != nil {
		return nil, fmt.Errorf("takeover: %w", ctx.Err())
	}

	for _, p := range probes {
		for _, c := range candidates {
			ev, ok := c.match(p)
			res.Attempts = append(res.Attempts, Attempt{
				Provider:      c.Provider,
				Rule:          c.Name,
				URL:           p.url,
				FinalURL:      p.finalURL,
				StatusCode:    p.status,
				ContentType:   p.contentType,
				Evidence:      ev,
				TruncatedBody: p.truncated,
				Matched:       ok,
				Err:           errString(p.err),
			})
		}
	}

	var best *compiledRule
	var bestProbe *probe
	var bestEvidence []string
	for i, c := range candidates {
		for _, p := range probes {
			ev, ok := c.match(p)
			if !ok {
				continue
			}
			if best == nil || sevRank(c.Severity) < sevRank(best.Severity) {
				best, bestProbe, bestEvidence = &candidates[i], p, ev
			}
			break
		}
	}
	if best != nil {
		matchedURL := bestProbe.url
		if bestProbe.finalURL != "" {
			matchedURL = bestProbe.finalURL
		}
		res.Status = StatusConfirmed
		res.Finding = &Finding{
			Domain:      res.Domain,
			CNAME:       cname,
			Provider:    best.Provider,
			Rule:        best.Name,
			Severity:    best.Severity,
			Confidence:  best.Confidence,
			Evidence:    bestEvidence,
			MatchedURL:  matchedURL,
			StatusCode:  bestProbe.status,
			ContentType: bestProbe.contentType,
		}
		if wcState == WildcardFailed {
			res.Reason = "wildcard check failed; result is NOT filtered for wildcard false positives"
		}
		return res, nil
	}

	if len(probes) == 0 {
		res.Status = StatusInconclusive
		res.Err = errors.New("no usable probe URLs")
		res.Reason = fmt.Sprintf("no usable probe URL for %d candidate rule(s)", len(candidates))
		return res, nil
	}

	// No evidence. Distinguish "checked and clean" from "could not check":
	// a body truncated at MaxBodyBytes may hide the fingerprint in its
	// unread tail, so not_vulnerable is only decisive when at least one
	// successful response was read in full.
	truncated, untruncated := 0, 0
	for _, p := range probes {
		if p.err != nil {
			continue
		}
		if p.truncated {
			truncated++
		} else {
			untruncated++
		}
	}
	if truncated > 0 && untruncated == 0 {
		res.Status = StatusInconclusive
		res.Err = fmt.Errorf(
			"all %d successful response(s) were truncated at MaxBodyBytes (%d bytes); takeover evidence may exist beyond the cap",
			truncated, d.cfg.MaxBodyBytes)
		res.Reason = fmt.Sprintf(
			"CNAME matched %d rule(s); all %d successful response(s) truncated at MaxBodyBytes and no evidence within the cap",
			len(candidates), truncated)
		return res, nil
	}

	var firstErr error
	allFailed := true
	for _, p := range probes {
		if p.err == nil {
			allFailed = false
			break
		}
		if firstErr == nil {
			firstErr = p.err
		}
	}
	if allFailed {
		if firstErr == nil {
			firstErr = errors.New("no usable probe URLs")
		}
		res.Status = StatusInconclusive
		res.Err = firstErr
		res.Reason = fmt.Sprintf("all %d probe(s) failed for %d candidate rule(s)", len(probes), len(candidates))
		return res, nil
	}
	res.Status = StatusNotVulnerable
	res.Reason = fmt.Sprintf("CNAME matched %d rule(s) but no HTTP evidence matched", len(candidates))
	return res, nil
}

// wildcardCheck resolves the wildcard verdict: precomputed input wins, then
// the hook. A hook error is logged and reported as WildcardFailed so the
// result carries an explicit "not wildcard-filtered" marker instead of
// being silently treated as filtered.
func (d *Detector) wildcardCheck(ctx context.Context, in Input) (WildcardState, *WildcardResult) {
	if in.Wildcard != nil {
		if in.Wildcard.Wildcard {
			return WildcardZone, in.Wildcard
		}
		return WildcardVerified, in.Wildcard
	}
	if d.cfg.WildcardHook == nil {
		return WildcardNone, nil
	}
	wc, err := d.cfg.WildcardHook(ctx, in.Domain)
	if err != nil {
		d.log.Warn("takeover: wildcard hook failed; result is not wildcard-filtered",
			"domain", in.Domain, "err", err)
		return WildcardFailed, nil
	}
	if wc.Wildcard {
		return WildcardZone, &wc
	}
	return WildcardVerified, &wc
}

// matchCandidates returns rules whose CNAME suffixes match the CNAME.
func (d *Detector) matchCandidates(cname string) []compiledRule {
	var out []compiledRule
	for _, r := range d.rule {
		if r.matchesCNAME(cname) {
			out = append(out, r)
		}
	}
	return out
}

// probeAll fetches every unique URL sequentially (cheap, footprint-friendly)
// and returns probes in first-seen order. Probe failures are recorded on the
// probe, never propagated.
func (d *Detector) probeAll(ctx context.Context, urls []string) []*probe {
	seen := make(map[string]struct{}, len(urls))
	var out []*probe
	for _, u := range urls {
		if _, dup := seen[u]; dup {
			continue
		}
		seen[u] = struct{}{}
		out = append(out, d.fetch(ctx, u))
		if err := ctx.Err(); err != nil {
			return out
		}
	}
	return out
}

// probeURLs decides which URLs to probe: caller-provided Input.URLs win,
// otherwise scheme://target is derived for each configured scheme (empty
// schemes falls back to https then http). The default target is the
// ORIGINAL domain — takeover evidence is Host-routed — while the CNAME
// target is only used for rule matching.
func probeURLs(schemes []string, target string, explicit []string, log *slog.Logger) []string {
	var out []string
	if len(explicit) > 0 {
		for _, raw := range explicit {
			u, err := url.Parse(strings.TrimSpace(raw))
			if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
				log.Warn("takeover: dropping invalid explicit probe URL", "url", raw)
				continue
			}
			out = append(out, u.String())
		}
		return out
	}
	if len(schemes) == 0 {
		schemes = []string{"https", "http"}
	}
	for _, s := range schemes {
		out = append(out, s+"://"+target)
	}
	return out
}

// normalizeHost turns a hostname or URL into a lowercase bare host.
func normalizeHost(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	if h, _, err := net.SplitHostPort(s); err == nil {
		s = h
	}
	s = strings.TrimSuffix(strings.TrimSpace(s), ".")
	return strings.ToLower(s)
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func sevRank(s Severity) int {
	switch s {
	case SevHigh:
		return 0
	case SevMedium:
		return 1
	default:
		return 2
	}
}
