package katana

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"sync"
	"time"

	"github.com/projectdiscovery/gologger"
	"github.com/projectdiscovery/gologger/levels"
	"github.com/projectdiscovery/katana/pkg/engine/standard"
	"github.com/projectdiscovery/katana/pkg/output"
	"github.com/projectdiscovery/katana/pkg/types"

	"github.com/xyuxu/xlens/internal/capability"
)

type Config struct {
	DefaultDepth int
	Concurrency  int
	RateLimit    int
	Timeout      time.Duration
}

type Adapter struct {
	cfg Config
	log *slog.Logger
}

var silenceOnce sync.Once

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
	opts := &types.Options{
		MaxDepth:     depth,
		Concurrency:  a.cfg.Concurrency,
		Parallelism:  a.cfg.Concurrency,
		RateLimit:    rateLimit,
		Strategy:     "depth-first",
		FieldScope:   "rdn",
		BodyReadSize: math.MaxInt32,
		Silent:       true,
		NoScope:      false,
		Context:      ctx,
		OnResult:     func(result output.Result) {},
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
	opts.OnResult = func(result output.Result) {
		if result.Request == nil || result.Request.URL == "" {
			return
		}
		emitMu.Lock()
		defer emitMu.Unlock()
		if emitErr != nil {
			return
		}
		cr := capability.CrawlResult{
			URL:    result.Request.URL,
			Method: result.Request.Method,
			Tag:    result.Request.Tag,
			Source: result.Request.Source,
		}
		if result.Response != nil {
			cr.StatusCode = result.Response.StatusCode
			cr.Technologies = result.Response.Technologies
		}
		if err := emit(cr); err != nil {
			emitErr = err
		}
	}

	crawlerOptions, err := types.NewCrawlerOptions(opts)
	if err != nil {
		return fmt.Errorf("create crawler options: %w", err)
	}
	defer func() { _ = crawlerOptions.Close() }()
	crawler, err := standard.New(crawlerOptions)
	if err != nil {
		return fmt.Errorf("create katana crawler: %w", err)
	}
	defer func() { _ = crawler.Close() }()

	done := make(chan error, 1)
	go func() {
		done <- crawler.Crawl(q.Root)
	}()
	select {
	case err := <-done:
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
