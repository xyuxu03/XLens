package katana

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"net"
	"net/url"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/net/publicsuffix"

	"github.com/projectdiscovery/goflags"
	"github.com/projectdiscovery/gologger"
	"github.com/projectdiscovery/gologger/levels"
	"github.com/projectdiscovery/katana/pkg/engine/headless"
	"github.com/projectdiscovery/katana/pkg/engine/standard"
	"github.com/projectdiscovery/katana/pkg/output"
	"github.com/projectdiscovery/katana/pkg/types"

	"github.com/xyuxu/xlens/internal/capability"
)

// crawler is the katana engine surface both the standard (net/http) and
// headless (go-rod browser) engines implement.
type crawler interface {
	Crawl(rootURL string) error
	Close() error
}

// discardWriter keeps routine results off stdout; skipped URLs and request
// errors remain available at Debug level for diagnosing empty crawls.
type discardWriter struct{ log *slog.Logger }

func (discardWriter) Close() error               { return nil }
func (discardWriter) Write(*output.Result) error { return nil }
func (d discardWriter) WriteErr(err *output.Error) error {
	if d.log != nil && err != nil {
		d.log.Debug("katana request error", "endpoint", err.Endpoint, "source", err.Source, "err", err.Error)
	}
	return nil
}
func (discardWriter) GetResultCount() int64 { return 0 }

// chromeCandidates are the browser binaries the headless engine can drive
// (go-rod launcher resolves them itself; this is the pre-flight existence
// check so a missing browser degrades to the standard crawler with a Warn
// instead of a failed job).
var chromeCandidates = []string{
	"google-chrome", "google-chrome-stable", "chromium", "chromium-browser",
	"chrome", "chrome-headless-shell",
}

func chromeAvailable() bool {
	for _, name := range chromeCandidates {
		if _, err := exec.LookPath(name); err == nil {
			return true
		}
	}
	return false
}

const maxCrawlResults = 200

type Config struct {
	DefaultDepth int
	Concurrency  int
	RateLimit    int
	Timeout      time.Duration
	// KnownFiles: "", "robots", "sitemap", "all" (default "all" — the
	// bug-bounty entry points robots.txt/sitemap.xml are free wins).
	KnownFiles string
	// FormExtraction + ScrapeJSResponses default on (endpoint surface).
	FormExtraction    bool
	ScrapeJSResponses bool
}

type Adapter struct {
	cfg Config
	log *slog.Logger
}

var silenceOnce sync.Once

// knownFilesMode resolves the crawl known-files mode: the job-level value
// (per-scan overlay) wins, then the adapter config, then "all".
func knownFilesMode(job, cfg string) string {
	value := cfg
	if job != "" {
		value = job
	}
	switch value {
	case "off", "none":
		return ""
	case "robots", "robotstxt":
		return "robotstxt"
	case "sitemap", "sitemapxml":
		return "sitemapxml"
	default:
		return "all"
	}
}

// crawlScope limits crawling to the root's registrable domain and its
// subdomains, including explicit ports. It replaces Katana's implicit host
// scope, which can leave only the seed document even when anchors exist.
func crawlScope(root string) string {
	zone := crawlZone(root)
	if zone == "" {
		return "a^" // invalid roots match nothing; the engine reports them separately
	}
	return `(?i)^https?://(?:[a-z0-9-]+\.)*` + regexp.QuoteMeta(zone) + `(?::\d+)?(?:/|$)`
}

func crawlZone(root string) string {
	u, err := url.Parse(strings.TrimSpace(root))
	if err != nil {
		return ""
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if net.ParseIP(host) != nil {
		return host
	}
	if registrable, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil {
		return registrable
	}
	return host
}

func crawlURLAllowed(root, raw string) bool {
	if strings.ContainsAny(raw, "*{}") {
		return false // template/wildcard paths are not concrete HTTP assets
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	zone := crawlZone(root)
	return zone != "" && (host == zone || strings.HasSuffix(host, "."+zone))
}

func New(cfg Config, log *slog.Logger) *Adapter {
	if cfg.Concurrency <= 0 {
		cfg.Concurrency = 10
	}
	if cfg.RateLimit <= 0 {
		cfg.RateLimit = 150
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 10 * time.Minute
	}
	// known-files default "all": robots.txt/sitemap.xml are free bug-bounty
	// entry points. The form/JS bools come from config (defaults on there);
	// New() never forces them — explicit yaml can turn either off.
	if cfg.KnownFiles == "" {
		cfg.KnownFiles = "all"
	}
	if log == nil {
		log = slog.Default()
	}
	silenceOnce.Do(func() {
		gologger.DefaultLogger.SetMaxLevel(levels.LevelError)
	})
	return &Adapter{cfg: cfg, log: log}
}

func (a *Adapter) Crawl(ctx context.Context, q capability.CrawlQuery, emit func(capability.CrawlResult) error) error {
	depth := q.Depth
	if depth <= 0 {
		depth = a.cfg.DefaultDepth
	}
	if depth <= 0 {
		depth = 3
	}
	rateLimit := q.RateLimit
	if rateLimit <= 0 {
		rateLimit = a.cfg.RateLimit
	}
	crawlCtx, stopCrawl := context.WithCancel(ctx)
	defer stopCrawl()
	opts := &types.Options{
		MaxDepth:       depth,
		MaxDomainPages: 500,
		Timeout:        10,
		Concurrency:    a.cfg.Concurrency,
		Parallelism:    a.cfg.Concurrency,
		RateLimit:      rateLimit,
		Strategy:       "breadth-first",
		FieldScope:     "rdn",
		BodyReadSize:   math.MaxInt32,
		Silent:         true,
		NoScope:        true,
		Scope:          goflags.StringSlice{crawlScope(q.Root)},
		// Endpoint surface (audit P0-B): known files (robots.txt/sitemap
		// and friends), form extraction, and lightweight JS-body scraping.
		// JSLuice is deliberately disabled: on large Nuxt bundles it blocked
		// ParseResponse before any discovered <a> link could be enqueued.
		KnownFiles:             knownFilesMode(q.KnownFiles, a.cfg.KnownFiles),
		FormExtraction:         q.FormExtraction || a.cfg.FormExtraction,
		ScrapeJSResponses:      q.ScrapeJSResponses || a.cfg.ScrapeJSResponses,
		ScrapeJSLuiceResponses: false,
		Context:                crawlCtx,
		OnResult:               func(result output.Result) {},
		OnSkipURL:              func(url string) { a.log.Debug("katana skip URL", "url", url) },
		// Authenticated crawling: extra request headers (incl. Cookie) so
		// session-protected pages and their JS are reachable.
		CustomHeaders: goflags.StringSlice(capability.HeaderPairs(q.Headers)),
	}
	// Outbound proxy (ADR 0008): katana honors http:// and socks5:// URLs.
	if q.Proxy != "" {
		opts.Proxy = q.Proxy
	}
	if q.Timeout > 0 {
		opts.CrawlDuration = q.Timeout
	}
	if len(q.OutOfScope) > 0 {
		opts.OutOfScope = q.OutOfScope
	}

	var emitMu sync.Mutex
	var emitErr error
	resultCount := 0
	var limitReached atomic.Bool
	opts.OnResult = func(result output.Result) {
		if result.Request == nil || result.Request.URL == "" || result.Response == nil || result.Response.Resp == nil {
			return
		}
		if !crawlURLAllowed(q.Root, result.Request.URL) {
			return
		}
		emitMu.Lock()
		defer emitMu.Unlock()
		if emitErr != nil {
			return
		}
		if resultCount >= maxCrawlResults {
			limitReached.Store(true)
			stopCrawl()
			return
		}
		resultCount++
		cr := capability.CrawlResult{
			URL:    result.Request.URL,
			Method: result.Request.Method,
			Tag:    result.Request.Tag,
			Source: result.Request.Source,
		}
		if result.Response != nil {
			cr.StatusCode = result.Response.StatusCode
			cr.Technologies = result.Response.Technologies
			if len(result.Response.Forms) > 0 {
				cr.Forms = make([]capability.CrawlForm, 0, len(result.Response.Forms))
				for _, form := range result.Response.Forms {
					cr.Forms = append(cr.Forms, capability.CrawlForm{
						Method: form.Method, Action: form.Action, Enctype: form.Enctype, Parameters: form.Parameters,
					})
				}
			}
		}
		if err := emit(cr); err != nil {
			emitErr = err
		}
	}

	useHeadless := false
	if q.Headless {
		if !chromeAvailable() {
			a.log.Warn("headless crawl requested but no Chrome/Chromium found on PATH; falling back to the standard crawler", "roots", q.Root)
		} else {
			// Engine-specific options must be set before NewCrawlerOptions;
			// changing opts afterwards leaves the browser launcher unaware of
			// the installed Chrome.
			opts.Headless = true
			opts.UseInstalledChrome = true
			useHeadless = true
		}
	}

	crawlerOptions, err := types.NewCrawlerOptions(opts)
	if err != nil {
		return fmt.Errorf("create crawler options: %w", err)
	}
	defer func() { _ = crawlerOptions.Close() }()
	// katana's StandardWriter prints every result to stdout via
	// gologger.Silent() regardless of the verbosity level — swap it for a
	// no-op so server logs stay clean (results ride OnResult).
	crawlerOptions.OutputWriter = discardWriter{log: a.log}
	var crawler crawler
	if useHeadless {
		hc, herr := headless.New(crawlerOptions)
		if herr != nil {
			return fmt.Errorf("create katana headless crawler: %w", herr)
		}
		crawler = hc
	}
	if crawler == nil {
		sc, serr := standard.New(crawlerOptions)
		if serr != nil {
			return fmt.Errorf("create katana crawler: %w", serr)
		}
		crawler = sc
	}
	defer func() { _ = crawler.Close() }()

	done := make(chan error, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				a.log.Error("katana panic", "panic", r)
				done <- fmt.Errorf("katana panic: %v", r)
			}
		}()
		done <- crawler.Crawl(q.Root)
	}()
	select {
	case err := <-done:
		if limitReached.Load() {
			return emitErr
		}
		if err != nil && ctx.Err() == nil {
			return fmt.Errorf("katana crawl: %w", err)
		}
	case <-ctx.Done():
		return ctx.Err()
	}
	emitMu.Lock()
	defer emitMu.Unlock()
	return emitErr
}
