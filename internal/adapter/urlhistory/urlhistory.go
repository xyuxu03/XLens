// Package urlhistory collects historical URLs for a domain from public
// archives — Wayback Machine CDX, Common Crawl index and AlienVault OTX —
// through one uniform Source interface. It is deliberately standalone so it
// can be unit-tested without network access and later wired into an XLens
// capability:
//
//   - Input (Fetcher.Fetch): Query{Domain, IncludeSubdomains, limits,
//     scheme filter, optional static-asset dropping, optional per-source
//     cursors}. All HTTP traffic goes through the *http.Client injected via
//     Config.Client; timeouts and any XLens scope/egress guard live on that
//     client's Transport. This package never dials on its own.
//   - Output: *Result with filtered, de-duplicated Records (Original +
//     Normalized URL, host, source name, timestamp/status/mime when the API
//     provides them), per-source replay-safe Cursors for resumption, and
//     per-source Errors. A failing source never aborts the others, and a
//     failed source is always visible in Errors — failures are never
//     silently swallowed into an "empty" result. Cursors: a resumed run
//     REPLAYS the in-flight page (never skipping undelivered records), so
//     callers dedupe by Record.Normalized across runs. Failure policy:
//     partial success is NOT a failure; the capability shim (QueryFetcher)
//     turns an ALL-sources-failed run into an explicit aggregated error so
//     an archive outage is never a silent empty result.
//   - Limits: Query.LimitPerSource bounds what each archive is asked for,
//     Query.TotalLimit bounds the aggregate; both are honoured even when
//     sources return more data. Response bodies are size-capped via
//     Config.MaxBodyBytes.
package urlhistory

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"
)

// ErrStop is the emit-error a Source must return (unmodified) when its emit
// callback asks it to stop fetching — the aggregator treats it as a normal,
// budget-driven termination rather than a source failure.
var ErrStop = errors.New("urlhistory: stop fetching")

// Record is one historical URL observation.
type Record struct {
	// Original is the URL exactly as the archive returned it.
	Original string
	// Normalized is the canonical form used for de-duplication:
	// lowercase scheme/host, default ports removed, fragments and
	// userinfo stripped, empty path normalised to "/".
	Normalized string
	// Host is the lowercase host (without port) of the URL.
	Host string
	// Source is the name of the archive that produced the record.
	Source string
	// Timestamp is the archive timestamp when available (e.g. Wayback
	// "20230115000000", OTX ISO date); otherwise empty.
	Timestamp string
	// Status is the archived HTTP status when the API provides one.
	Status string
	// MimeType is the archived MIME type when the API provides one.
	MimeType string
}

// SourceError records a per-source failure; other sources are unaffected.
type SourceError struct {
	Source string
	Err    string
}

func (e SourceError) Error() string { return fmt.Sprintf("urlhistory: source %s: %s", e.Source, e.Err) }

// Query describes one collection run.
type Query struct {
	// Domain is the target domain (bare host, scheme/port optional and
	// stripped). Required.
	Domain string
	// IncludeSubdomains widens the archive queries to subdomains and
	// relaxes the output filter accordingly. When false only URLs on
	// Domain itself are kept.
	IncludeSubdomains bool
	// LimitPerSource caps what each archive is asked for; 0 falls back
	// to Config.DefaultLimit.
	LimitPerSource int
	// TotalLimit caps the aggregated result after filtering and
	// de-duplication; 0 means unbounded.
	TotalLimit int
	// MaxPages bounds paginated sources (Common Crawl pages, OTX
	// offsets); 0 uses each source's own default.
	MaxPages int
	// Schemes keeps only these URL schemes; default {"http", "https"}.
	Schemes []string
	// DropStatic drops obvious static assets (images, stylesheets,
	// fonts, media). The extension list can be overridden via
	// StaticExtensions (entries with or without leading dot).
	DropStatic bool
	// StaticExtensions overrides the built-in static list when non-nil.
	StaticExtensions []string
	// Cursor carries per-source continuation tokens from a previous
	// Result.Cursors to resume pagination.
	Cursor map[string]string
}

// Result is the aggregate outcome of one collection run.
type Result struct {
	// Records are filtered, de-duplicated and (optionally) capped, in
	// source order.
	Records []Record
	// Errors lists every source that failed. Empty means every source
	// completed (possibly with zero URLs). Never nil-ambiguous: a run
	// with only failures returns no Records and len(Errors) > 0.
	Errors []SourceError
	// Cursors holds per-source continuation tokens for sources that
	// stopped before exhausting the archive. A non-empty value continues
	// after the delivered data (next page / offset / resume key); an
	// empty value means "re-issue the first request". Both are replay
	// cursors: a resumed run re-delivers the records of the in-flight
	// page — nothing is skipped, and dedupe by Record.Normalized makes
	// replay idempotent. Cursors are NOT stable record positions.
	Cursors map[string]string
}

// Source is one archive API. Fetch must:
//
//   - use env.Client for every request (never a private client);
//   - treat emit errors as a stop signal and return them unchanged
//     (ErrStop is the aggregator's budget signal, other errors are
//     recorded as that source's failure);
//   - return (cursor, err) with replay-safe semantics: when the archive
//     is exhausted return ""; when it stopped at a page boundary with
//     more data return the next-page cursor; when emit stopped mid-page
//     (ErrStop or any emit error) return the REPLAY cursor of the
//     in-flight request — the same page is re-fetched and re-delivered on
//     resume, so no undelivered record is ever skipped. The replay cursor
//     may be "" (restart from the first request). Callers dedupe by
//     Record.Normalized;
//   - respect ctx cancellation and never swallow it as "no data".
type Source interface {
	Name() string
	Fetch(ctx context.Context, env Env, q SourceQuery, emit func(Record) error) (cursor string, err error)
}

// Env carries the runtime plumbing every source needs: the injected HTTP
// client (with whatever scope/egress guard the caller installed), the
// response size cap and a logger. The Fetcher fills it; tests fill it with
// an httptest-backed client.
type Env struct {
	Client       *http.Client
	MaxBodyBytes int64
	Log          *slog.Logger
}

// Get performs a GET through Env.Client and returns the (size-capped)
// body. Non-2xx responses and oversized bodies are errors.
func (e Env) Get(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := e.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
	return readLimited(resp.Body, e.MaxBodyBytes)
}

// readLimited reads at most max bytes; exceeding the cap yields
// ErrResponseTooLarge together with the first max bytes.
func readLimited(r io.Reader, max int64) ([]byte, error) {
	if max <= 0 {
		max = 1
	}
	data, err := io.ReadAll(io.LimitReader(r, max+1))
	if err != nil {
		return data, err
	}
	if int64(len(data)) > max {
		return data[:max], ErrResponseTooLarge
	}
	return data, nil
}

// SourceQuery is the normalised query a Source receives. Limit is the
// server-side cap for the request(s); the output filter and the total cap
// are applied by the aggregator.
type SourceQuery struct {
	Domain            string
	IncludeSubdomains bool
	Limit             int
	MaxPages          int
	// Cursor resumes from a previous Result.Cursors token; "" starts
	// from the beginning (which is also the replay target after a
	// first-page budget stop).
	Cursor string
	// PageDelay pauses between pages of the same source to stay
	// rate-limit friendly.
	PageDelay time.Duration
}

// Config configures a Fetcher. Client is required; everything else has a
// safe default.
type Config struct {
	// Client performs every archive request. It must be non-nil and must
	// already carry production hardening plus any XLens scope/egress
	// guard on its Transport.
	Client *http.Client
	// MaxBodyBytes caps how much of each archive response is read.
	// Default: 8 MiB. Exceeding it fails that source's request.
	MaxBodyBytes int64
	// Sources to query; empty means DefaultSources().
	Sources []Source
	// DefaultLimit is used when Query.LimitPerSource is 0.
	// Default: 1000.
	DefaultLimit int
	// SourceConcurrency bounds how many sources are fetched at once.
	// Default: 4.
	SourceConcurrency int
	// PageDelay pauses between paginated requests of the same source to
	// stay rate-limit friendly. Default: 0.
	PageDelay time.Duration
	// Log receives diagnostics. Nil falls back to slog.Default().
	Log *slog.Logger
}

// Fetcher queries a set of archives for historical URLs.
type Fetcher struct {
	cfg Config
	log *slog.Logger
}

// New validates the configuration and returns a Fetcher.
func New(cfg Config) (*Fetcher, error) {
	if cfg.Client == nil {
		return nil, errors.New("urlhistory: Config.Client is required (inject a hardened, scope-guarded *http.Client)")
	}
	if len(cfg.Sources) == 0 {
		cfg.Sources = DefaultSources()
	}
	if cfg.MaxBodyBytes <= 0 {
		cfg.MaxBodyBytes = 8 << 20
	}
	if cfg.DefaultLimit <= 0 {
		cfg.DefaultLimit = 1000
	}
	if cfg.SourceConcurrency <= 0 {
		cfg.SourceConcurrency = 4
	}
	log := cfg.Log
	if log == nil {
		log = slog.Default()
	}
	return &Fetcher{cfg: cfg, log: log}, nil
}

// Fetch runs all configured sources for q and aggregates the outcome.
// It returns (nil, err) only for invalid input or a cancelled context; a
// cancelled run still yields the partial Result alongside the error.
func (f *Fetcher) Fetch(ctx context.Context, q Query) (*Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("urlhistory: %w", err)
	}
	domain, err := normalizeDomain(q.Domain)
	if err != nil {
		return nil, err
	}
	schemes := normalizeSchemes(q.Schemes)
	perSource := q.LimitPerSource
	if perSource <= 0 {
		perSource = f.cfg.DefaultLimit
	}
	exts := staticExts(q)

	collect := &collector{
		schemes: schemes,
		domain:  domain,
		subs:    q.IncludeSubdomains,
		static:  exts,
		seen:    make(map[string]struct{}),
		counts:  make(map[string]int, len(f.cfg.Sources)),
		per:     perSource,
		total:   q.TotalLimit,
	}
	env := Env{
		Client:       f.cfg.Client,
		MaxBodyBytes: f.cfg.MaxBodyBytes,
		Log:          f.log,
	}

	type outcome struct {
		cursor string
		err    error
	}
	outcomes := make([]outcome, len(f.cfg.Sources))
	parts := make([][]Record, len(f.cfg.Sources))

	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(f.cfg.SourceConcurrency)
	for i, src := range f.cfg.Sources {
		i, src := i, src
		g.Go(func() error {
			var local []Record
			cursor, err := src.Fetch(gctx, env, SourceQuery{
				Domain:            domain,
				IncludeSubdomains: q.IncludeSubdomains,
				Limit:             perSource,
				MaxPages:          q.MaxPages,
				Cursor:            q.Cursor[src.Name()],
				PageDelay:         f.cfg.PageDelay,
			}, collect.emitFor(src.Name(), &local))
			parts[i] = local
			outcomes[i] = outcome{cursor: cursor, err: err}
			return nil // per-source failures are reported, not fatal
		})
	}
	_ = g.Wait()

	res := &Result{Records: make([]Record, 0, collect.totalRecords()), Cursors: map[string]string{}}
	for i, src := range f.cfg.Sources {
		res.Records = append(res.Records, parts[i]...)
		oc := outcomes[i]
		switch {
		case errors.Is(oc.err, ErrStop):
			// Budget stop: the returned cursor replays the in-flight
			// request (it may be "" — restart). Recording it even when
			// empty is the point: "" is a resumable position, not
			// "exhausted".
			res.Cursors[src.Name()] = oc.cursor
		case oc.err != nil:
			res.Errors = append(res.Errors, SourceError{Source: src.Name(), Err: oc.err.Error()})
			if oc.cursor != "" {
				res.Cursors[src.Name()] = oc.cursor
			}
		case oc.cursor != "":
			res.Cursors[src.Name()] = oc.cursor
		}
	}
	if err := ctx.Err(); err != nil {
		return res, fmt.Errorf("urlhistory: %w", err)
	}
	return res, nil
}

// collector applies filtering, de-duplication and caps. emitFor hands out a
// per-source emit closure so each source's records keep their relative
// order; the global seen-set is shared so duplicates across sources are
// dropped too.
type collector struct {
	schemes []string
	domain  string
	subs    bool
	static  map[string]struct{}

	mu     sync.Mutex
	seen   map[string]struct{}
	counts map[string]int
	per    int
	total  int
}

func (c *collector) emitFor(src string, local *[]Record) func(Record) error {
	return func(rec Record) error {
		norm, host, hostname, ok := normalizeURL(rec.Original)
		if !ok {
			return nil // junk URL (bad parse, non-http scheme) — drop, not an error
		}
		if !slices.Contains(c.schemes, schemeOf(rec.Original)) {
			return nil
		}
		if !hostInScope(hostname, c.domain, c.subs) {
			return nil
		}
		if len(c.static) > 0 && isStatic(norm, c.static) {
			return nil
		}
		rec.Normalized, rec.Host = norm, host
		if rec.Source == "" {
			rec.Source = src
		}

		c.mu.Lock()
		defer c.mu.Unlock()
		if _, dup := c.seen[norm]; dup {
			return nil // duplicate: not progress, not a stop
		}
		if c.total > 0 && len(c.seen) >= c.total {
			return ErrStop
		}
		if c.counts[src] >= c.per {
			return ErrStop
		}
		c.seen[norm] = struct{}{}
		c.counts[src]++
		*local = append(*local, rec)
		return nil
	}
}

func (c *collector) totalRecords() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.seen)
}

// normalizeDomain strips scheme/port/path from a domain input and rejects
// values that cannot be a host.
func normalizeDomain(s string) (string, error) {
	raw := strings.TrimSpace(s)
	s = strings.ToLower(raw)
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	if h, _, err := net.SplitHostPort(s); err == nil {
		s = h
	}
	s = strings.TrimSuffix(strings.TrimPrefix(s, "*."), ".")
	if s == "" || !strings.Contains(s, ".") {
		return "", fmt.Errorf("urlhistory: invalid domain %q", raw)
	}
	return s, nil
}

func normalizeSchemes(in []string) []string {
	if len(in) == 0 {
		return []string{"http", "https"}
	}
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.ToLower(strings.TrimSpace(s))
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// normalizeURL canonicalises a raw URL for dedup/filtering. host is the
// netloc (with a non-default port when present, for Record.Host);
// hostname is the bare lowercase host used for scope checks. It returns
// ok=false for URLs that are not parseable absolute http(s) URLs — which is
// how data:/javascript:/mailto: and malformed entries are dropped.
func normalizeURL(raw string) (norm, host, hostname string, ok bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", "", "", false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", "", "", false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", "", "", false
	}
	hostname = strings.ToLower(u.Hostname())
	if hostname == "" {
		return "", "", "", false
	}
	hostname = strings.TrimSuffix(hostname, ".")
	host = hostname
	if p := u.Port(); p != "" && !(scheme == "http" && p == "80") && !(scheme == "https" && p == "443") {
		host = hostname + ":" + p
	}
	c := *u
	c.Scheme = scheme
	c.Host = host
	c.User = nil
	c.Fragment = ""
	c.RawFragment = ""
	if c.Path == "" {
		c.Path = "/"
	}
	return c.String(), host, hostname, true
}

func schemeOf(raw string) string {
	i := strings.Index(raw, "://")
	if i <= 0 {
		return ""
	}
	return strings.ToLower(raw[:i])
}

// hostInScope keeps hosts on domain (plus subdomains when includeSub).
func hostInScope(host, domain string, includeSub bool) bool {
	if host == domain {
		return true
	}
	return includeSub && strings.HasSuffix(host, "."+domain)
}

// staticExts builds the static-asset extension set for the query.
func staticExts(q Query) map[string]struct{} {
	if !q.DropStatic {
		return nil
	}
	list := q.StaticExtensions
	if list == nil {
		list = defaultStaticExtensions
	}
	out := make(map[string]struct{}, len(list))
	for _, e := range list {
		e = strings.ToLower(strings.TrimSpace(e))
		if e == "" {
			continue
		}
		out[strings.TrimPrefix(e, ".")] = struct{}{}
	}
	return out
}

// defaultStaticExtensions lists obvious static asset types. JavaScript is
// deliberately NOT in the list: JS files are primary recon targets.
var defaultStaticExtensions = []string{
	".css", ".png", ".jpg", ".jpeg", ".gif", ".svg", ".ico", ".webp", ".bmp",
	".tiff", ".tif", ".avif", ".woff", ".woff2", ".ttf", ".eot", ".otf",
	".mp4", ".mp3", ".avi", ".mov", ".webm", ".flv", ".wmv", ".m4a", ".aac",
	".wav", ".ogg", ".woff2",
}

// isStatic reports whether the URL path ends in a static extension.
func isStatic(normalizedURL string, static map[string]struct{}) bool {
	u, err := url.Parse(normalizedURL)
	if err != nil {
		return false
	}
	ext := strings.TrimPrefix(strings.ToLower(path.Ext(u.Path)), ".")
	if ext == "" {
		return false
	}
	_, ok := static[ext]
	return ok
}

// bodyReader was merged into Env.Get/readLimited; nothing else is needed
// at package level.

// ErrResponseTooLarge is returned when an archive response exceeds
// Config.MaxBodyBytes. It fails only the offending source.
var ErrResponseTooLarge = errors.New("urlhistory: response body exceeds size limit")
