// Package runtimecrawl is a runtime (in-browser) web crawler that implements
// capability.WebCrawler by driving a local Chrome/Chromium over CDP (go-rod).
//
// Unlike the static katana adapter, this adapter lets the page's own
// JavaScript execute and observes what the running application actually
// requests: Document navigations, fetch/XHR calls and script loads. It also
// walks the rendered DOM (including shadow roots) to collect same-origin
// links, frontend routes and forms, and performs a strictly bounded set of
// safe menu/tab interactions.
//
// Non-goals of the first version (documented in README.md): form submission
// (q.AutomaticFormFill is never honored), MITM/stealth techniques, response
// body capture, cookie/localStorage reads, AI-driven policy, authentication
// mocking, recording/replay, and persistent WebSocket sessions.
package runtimecrawl

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/netx"
)

// Source emitted on every CrawlResult. One stable value so the reducer can
// recognize runtime-crawl observations later; the sub-source is carried by
// the Tag field (document/xhr/fetch/script/dom/form/route/popup).
const SourceRuntime = "runtime"

// Conservative defaults. Runtime visits drive a real browser: they are far
// more expensive than katana's net/http requests, so the page budget is small
// by default and q.MaxPages/q.MaxResults can only tighten or expand within
// the caller's own intent.
const (
	defaultMaxDepth         = 2
	defaultMaxPages         = 12
	defaultMaxResults       = 200
	defaultMaxInteractions  = 10
	defaultMaxClicksPerPage = 3
	defaultMaxSimilar       = 8
	defaultPageTimeout      = 20 * time.Second
	defaultClickTimeout     = 5 * time.Second
	defaultNetworkIdle      = 1500 * time.Millisecond
	defaultTotalTimeout     = 180 * time.Second
)

// Config keeps the runtime crawler conservative. There is deliberately no
// knob that could weaken Chrome's security posture (no arbitrary extra
// command-line flags, no --disable-web-security, no stealth).
type Config struct {
	// ChromePath is an explicit local Chrome/Chromium binary. Empty uses
	// go-rod's launcher.LookPath(). A missing browser fails the crawl with
	// an explicit error; the adapter never downloads anything.
	ChromePath string
	// Budget knobs. Zero values take the conservative defaults above.
	MaxDepth         int
	MaxPages         int
	MaxResults       int
	MaxInteractions  int
	MaxClicksPerPage int
	// MaxSimilar is the per-dedup-key variant count above which additional
	// similar requests are only counted as merged diagnostics.
	MaxSimilar int
	// PageTimeout bounds one page visit (navigation + idle + interactions).
	PageTimeout time.Duration
	// ClickTimeout bounds the idle wait after one interaction.
	ClickTimeout time.Duration
	// NetworkIdle is the sustained no-network window that ends a wait.
	NetworkIdle time.Duration
	// TotalTimeout is the crawl budget used when CrawlQuery.Timeout is 0.
	TotalTimeout time.Duration
}

// Adapter implements capability.WebCrawler. It carries no cross-call state
// beyond config and logger: every Crawl launches and releases one throwaway
// Chrome instance.
type Adapter struct {
	cfg Config
	log *slog.Logger
}

var _ capability.WebCrawler = (*Adapter)(nil)

// New fills conservative defaults for zero config values and falls back to
// slog.Default() for a nil logger.
func New(cfg Config, log *slog.Logger) *Adapter {
	if cfg.MaxDepth <= 0 {
		cfg.MaxDepth = defaultMaxDepth
	}
	if cfg.MaxPages <= 0 {
		cfg.MaxPages = defaultMaxPages
	}
	if cfg.MaxResults <= 0 {
		cfg.MaxResults = defaultMaxResults
	}
	if cfg.MaxInteractions <= 0 {
		cfg.MaxInteractions = defaultMaxInteractions
	}
	if cfg.MaxClicksPerPage <= 0 {
		cfg.MaxClicksPerPage = defaultMaxClicksPerPage
	}
	if cfg.MaxSimilar <= 0 {
		cfg.MaxSimilar = defaultMaxSimilar
	}
	if cfg.PageTimeout <= 0 {
		cfg.PageTimeout = defaultPageTimeout
	}
	if cfg.ClickTimeout <= 0 {
		cfg.ClickTimeout = defaultClickTimeout
	}
	if cfg.NetworkIdle <= 0 {
		cfg.NetworkIdle = defaultNetworkIdle
	}
	if cfg.TotalTimeout <= 0 {
		cfg.TotalTimeout = defaultTotalTimeout
	}
	if log == nil {
		log = slog.Default()
	}
	return &Adapter{cfg: cfg, log: log}
}

// budget is the resolved bound set for one crawl. MaxPages/MaxResults come
// from the query (adapter defaults otherwise); depth and interactions are
// adapter-side conservative caps that the query can only lower.
type budget struct {
	depth        int
	pages        int
	results      int
	interactions int
	clicksPage   int
	maxSimilar   int
	perPage      time.Duration
	clickIdle    time.Duration
	netIdle      time.Duration
	total        time.Duration
	delay        time.Duration
}

func (a *Adapter) resolveBudget(q capability.CrawlQuery) budget {
	b := budget{
		depth:        a.cfg.MaxDepth,
		pages:        firstPositive(q.MaxPages, a.cfg.MaxPages),
		results:      firstPositive(q.MaxResults, a.cfg.MaxResults),
		interactions: a.cfg.MaxInteractions,
		clicksPage:   a.cfg.MaxClicksPerPage,
		maxSimilar:   a.cfg.MaxSimilar,
		perPage:      a.cfg.PageTimeout,
		clickIdle:    a.cfg.ClickTimeout,
		netIdle:      a.cfg.NetworkIdle,
		total:        a.cfg.TotalTimeout,
	}
	if q.Depth > 0 && q.Depth < b.depth {
		b.depth = q.Depth
	}
	if q.Timeout > 0 {
		b.total = q.Timeout
	}
	if q.RateLimit > 0 {
		b.delay = time.Second / time.Duration(q.RateLimit)
	}
	return b
}

func firstPositive(v, def int) int {
	if v > 0 {
		return v
	}
	return def
}

// pendingVisit is one frontier entry. URL is the absolute normalized page
// URL; depth counts navigations away from the root.
type pendingVisit struct {
	url   string
	depth int
}

type crawlStats struct {
	pagesVisited     int
	pagesFailed      int
	resultsEmitted   int
	similar          int
	similarOverLimit int
	interactionsUsed int
}

// Crawl navigates the root URL in a real browser, observes runtime requests
// and rendered DOM, and emits bounded, deduplicated capability.CrawlResult
// records. See README.md for the full contract; invariants enforced here:
//
//   - three scope layers: queue enqueue, CDP Fetch gate, pre-emit recheck;
//   - no response bodies, cookies, Authorization headers or localStorage are
//     ever read, emitted or logged;
//   - forms are never submitted and dangerous actions never clicked;
//   - budgets (pages, results, depth, interactions, time) are conservative
//     and ctx cancellation releases Chrome.
func (a *Adapter) Crawl(ctx context.Context, q capability.CrawlQuery, emit func(capability.CrawlResult) error) error {
	if err := netx.Validate(q.Proxy); err != nil {
		return fmt.Errorf("runtimecrawl: proxy: %w", err)
	}
	sc, err := parseScope(q.Root, q.OutOfScope)
	if err != nil {
		return fmt.Errorf("runtimecrawl: %w", err)
	}
	if q.AutomaticFormFill {
		// Deliberately not implemented: the first version never submits
		// forms, even when asked to. Make that visible instead of silent.
		a.log.Debug("runtimecrawl: AutomaticFormFill requested but form submission is not implemented; ignoring")
	}

	b := a.resolveBudget(q)
	crawlCtx, cancelCrawl := context.WithTimeout(ctx, b.total)
	defer cancelCrawl()

	rt, err := launchRuntime(launchParams{
		chromePath:  a.cfg.ChromePath,
		proxy:       q.Proxy,
		headers:     q.Headers,
		scope:       sc,
		pageTimeout: b.perPage,
		clickIdle:   b.clickIdle,
		netIdle:     b.netIdle,
	}, a.log)
	if err != nil {
		return fmt.Errorf("runtimecrawl: start local Chrome (install chromium/google-chrome or set adapters.runtimecrawl.chrome_path): %w", err)
	}
	defer rt.shutdown()

	queue := []pendingVisit{{url: sc.rootURL, depth: 0}}
	seenVisits := newSeenStore()
	seenEmits := newSeenStore()
	interactionsLeft := b.interactions
	stats := crawlStats{}

	for len(queue) > 0 && stats.pagesVisited < b.pages && stats.resultsEmitted < b.results {
		if crawlCtx.Err() != nil {
			return crawlCtx.Err()
		}
		next := queue[0]
		queue = queue[1:]

		visitURL, ok := normalizeURL(next.url)
		if !ok || !sc.allow(visitURL) { // queue entries are pre-checked but re-verify
			continue
		}
		if next.depth > b.depth {
			continue
		}
		if _, merged := seenVisits.claim(dedupKey("GET", visitURL, tagVisit, nil), visitURL.String()); merged {
			continue // same path template already navigated (value churn)
		}

		clicks := b.clicksPage
		if clicks > interactionsLeft {
			clicks = interactionsLeft
		}
		report, err := rt.visit(crawlCtx, visitURL, clicks)
		if err != nil {
			if crawlCtx.Err() != nil {
				return crawlCtx.Err()
			}
			stats.pagesVisited++ // failures consume the page budget on purpose
			if next.depth == 0 {
				// A dead root must never fake success with zero results.
				return fmt.Errorf("runtimecrawl: root visit %s failed: %w", visitURL.Host, err)
			}
			stats.pagesFailed++
			a.log.Debug("runtimecrawl: page visit failed, continuing", "err", err.Error(), "url", visitURL.String())
			continue
		}
		stats.pagesVisited++
		interactionsLeft -= report.clicksDone
		stats.interactionsUsed += report.clicksDone

		// Emit this visit's observations (sorted deterministically inside
		// the report). Layer 3: re-normalize, re-check scope, re-check locked
		// requests, dedup by key+tag before emitting.
		for _, c := range report.candidates {
			if stats.resultsEmitted >= b.results {
				break
			}
			u, ok := normalizeForTag(c.tag, c.url)
			if !ok || !sc.allow(u) || rt.gateBlockedURL(u.String()) {
				continue
			}
			key := dedupKey(c.method, u, c.tag, c.bodyKeys)
			if _, merged := seenEmits.claim(key, u.String()); merged {
				stats.similar++
				// Limit similar-request tracking: past the per-key budget the
				// variants are only counted (never re-emitted, never
				// tracked individually) and the milestone is logged with the
				// VALUE-FREE dedup key (template path, no parameter values).
				if seenEmits.mergedForKey(key) == b.maxSimilar {
					stats.similarOverLimit++
					a.log.Debug("runtimecrawl: similar requests merged beyond limit", "key", key)
				}
				continue
			}
			stats.resultsEmitted++
			if err := emit(capability.CrawlResult{
				URL:        u.String(),
				Method:     c.method,
				Tag:        c.tag,
				Source:     SourceRuntime,
				StatusCode: c.status,
				Forms:      c.forms,
			}); err != nil {
				return fmt.Errorf("runtimecrawl: emit: %w", err)
			}
		}

		// Layer 1: extend the frontier with same-origin links the caller did
		// not exclude and that do not look like destructive actions. Raw
		// anchors are plain GET navigations: never a form submission.
		if next.depth < b.depth && stats.pagesVisited < b.pages {
			for _, link := range report.navCandidates {
				if len(queue) >= maxQueueBacklog {
					break
				}
				u, ok := normalizeURL(link)
				if !ok || !sc.allow(u) || dangerousURL(u) {
					continue
				}
				queue = append(queue, pendingVisit{url: u.String(), depth: next.depth + 1})
			}
		}

		if b.delay > 0 && len(queue) > 0 {
			select {
			case <-crawlCtx.Done():
				return crawlCtx.Err()
			case <-time.After(b.delay):
			}
		}
	}

	diag := rt.stats()
	a.log.Debug("runtimecrawl finished",
		"pages_visited", stats.pagesVisited,
		"pages_failed", stats.pagesFailed,
		"results", stats.resultsEmitted,
		"similar_merged", stats.similar,
		"similar_over_limit", stats.similarOverLimit,
		"interactions", stats.interactionsUsed,
		"blocked_scheme", diag.blockedScheme,
		"blocked_out_of_scope", diag.blockedOutOfScope,
		"cross_origin_scripts", diag.crossOriginScripts,
		"popups_closed", diag.popupsClosed,
		"dialogs_accepted", diag.dialogsAccepted,
	)
	return nil
}

// maxQueueBacklog bounds the frontier: interactions and DOM links can be
// large on menu-heavy pages, and the page/depth budgets already contain the
// crawl. The rest of a saturated queue is discarded deterministically.
const maxQueueBacklog = 512
