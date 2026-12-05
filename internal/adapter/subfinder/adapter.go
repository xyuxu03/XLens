package subfinder

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/projectdiscovery/goflags"
	"github.com/projectdiscovery/gologger"
	"github.com/projectdiscovery/gologger/levels"
	"github.com/projectdiscovery/subfinder/v2/pkg/resolve"
	subrunner "github.com/projectdiscovery/subfinder/v2/pkg/runner"

	"github.com/xyuxu/xlens/internal/adapter/adapterpool"
	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/netx"
)

type Config struct {
	Sources        []string
	ExcludeSources []string
	Threads        int
	TimeoutSec     int
	MaxEnumMinutes int
}

func DefaultConfig() Config {
	return Config{Threads: 10, TimeoutSec: 60, MaxEnumMinutes: 8}
}

// sourceTimeout separates the job's overall deadline from each passive
// source's HTTP timeout. A five-minute job must not turn into five minutes of
// waiting for every slow source; the job context still enforces the total.
func sourceTimeout(job time.Duration, configuredSec int) int {
	timeout := configuredSec
	if job > 0 {
		seconds := int(job.Seconds())
		if seconds > 0 && (timeout <= 0 || seconds < timeout) {
			timeout = seconds
		}
	}
	return timeout
}

type Adapter struct {
	cfg     Config
	log     *slog.Logger
	runners *adapterpool.Pool[*subRunner]
}

// subRunner couples a subfinder runner with its options so the result
// callback can be swapped per job while the runner is checked out
// exclusively (one runner per job, reused across jobs with identical options).
type subRunner struct {
	r    *subrunner.Runner
	opts *subrunner.Options
}

var silenceOnce sync.Once

func New(cfg Config, log *slog.Logger) *Adapter {
	if cfg.Threads == 0 {
		cfg.Threads = 10
	}
	if cfg.TimeoutSec == 0 {
		cfg.TimeoutSec = 60
	}
	if cfg.MaxEnumMinutes == 0 {
		cfg.MaxEnumMinutes = 8
	}
	if log == nil {
		log = slog.Default()
	}
	silenceOnce.Do(func() {
		gologger.DefaultLogger.SetMaxLevel(levels.LevelError)
	})
	return &Adapter{cfg: cfg, log: log, runners: adapterpool.New[*subRunner]()}
}

func (a *Adapter) Enumerate(ctx context.Context, q capability.SubdomainQuery, emit func(capability.Subdomain) error) error {
	sources := q.Sources
	if len(sources) == 0 {
		sources = a.cfg.Sources
	}
	// Passive enumeration is opt-in: the default config has no sources, and
	// subfinder's own empty-list fallback would otherwise run its default
	// free sources. Free sources are rate-limited and can dominate the
	// subdomain stage, so an empty list means "skip passive enumeration".
	if len(sources) == 0 {
		a.log.Debug("subfinder passive enumeration disabled: no sources configured")
		return nil
	}
	// Outbound proxy (ADR 0008): subfinder's passive-source HTTP APIs accept
	// an http proxy only; socks5 URLs are skipped with a warning.
	proxy := q.Proxy
	switch {
	case proxy == "":
	case netx.Scheme(proxy) == "http", netx.Scheme(proxy) == "https":
	default:
		a.log.Warn("subfinder proxy requires http scheme; running passive sources directly", "proxy_scheme", netx.Scheme(proxy))
		proxy = ""
	}
	poolKey := strings.Join(sources, ",") + "|" + q.Timeout.String() + "|" + proxy
	item, err := a.runners.Acquire(poolKey, func() (*subRunner, error) {
		opts := &subrunner.Options{
			Threads:            a.cfg.Threads,
			Timeout:            a.cfg.TimeoutSec,
			MaxEnumerationTime: a.cfg.MaxEnumMinutes,
		}
		if len(sources) > 0 {
			opts.Sources = goflags.StringSlice(sources)
		}
		if len(a.cfg.ExcludeSources) > 0 {
			opts.ExcludeSources = goflags.StringSlice(a.cfg.ExcludeSources)
		}
		if q.Timeout > 0 {
			opts.Timeout = sourceTimeout(q.Timeout, a.cfg.TimeoutSec)
		}
		if proxy != "" {
			opts.Proxy = proxy
		}
		r, err := subrunner.NewRunner(opts)
		if err != nil {
			return nil, fmt.Errorf("create subfinder runner: %w", err)
		}
		return &subRunner{r: r, opts: opts}, nil
	})
	if err != nil {
		return err
	}
	sr := item.Val
	defer a.runners.Release(item)

	var mu sync.Mutex
	var emitErr error
	// Swap the callback under exclusive checkout: the pooled runner is owned
	// by exactly one job at a time, so mutation is race-free.
	sr.opts.ResultCallback = func(entry *resolve.HostEntry) {
		if entry == nil || entry.Host == "" {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if emitErr != nil {
			return
		}
		if err := emit(capability.Subdomain{Host: entry.Host, Source: entry.Source}); err != nil {
			emitErr = err
		}
	}

	if _, err := sr.r.EnumerateSingleDomainWithCtx(ctx, q.Domain, nil); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("enumerate %s: %w", q.Domain, err)
	}
	mu.Lock()
	defer mu.Unlock()
	return emitErr
}
