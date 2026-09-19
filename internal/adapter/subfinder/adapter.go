package subfinder

import (
	"context"
	"fmt"
	"log/slog"
	"sync"

	"github.com/projectdiscovery/goflags"
	"github.com/projectdiscovery/gologger"
	"github.com/projectdiscovery/gologger/levels"
	"github.com/projectdiscovery/subfinder/v2/pkg/resolve"
	subrunner "github.com/projectdiscovery/subfinder/v2/pkg/runner"

	"github.com/xyuxu/xlens/internal/capability"
)

type Config struct {
	ProviderConfig string
	Sources        []string
	ExcludeSources []string
	Threads        int
	TimeoutSec     int
	MaxEnumMinutes int
}

func DefaultConfig() Config {
	return Config{Threads: 10, TimeoutSec: 60, MaxEnumMinutes: 8}
}

type Adapter struct {
	cfg Config
	log *slog.Logger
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
	return &Adapter{cfg: cfg, log: log}
}

func (a *Adapter) Enumerate(ctx context.Context, q capability.SubdomainQuery, emit func(capability.Subdomain) error) error {
	sources := q.Sources
	if len(sources) == 0 {
		sources = a.cfg.Sources
	}
	opts := &subrunner.Options{
		Threads:            a.cfg.Threads,
		Timeout:            a.cfg.TimeoutSec,
		MaxEnumerationTime: a.cfg.MaxEnumMinutes,
		ProviderConfig:     a.cfg.ProviderConfig,
	}
	if len(sources) > 0 {
		opts.Sources = goflags.StringSlice(sources)
	}
	if len(a.cfg.ExcludeSources) > 0 {
		opts.ExcludeSources = goflags.StringSlice(a.cfg.ExcludeSources)
	}
	if q.Timeout > 0 {
		opts.Timeout = int(q.Timeout.Seconds())
	}

	var mu sync.Mutex
	var emitErr error
	opts.ResultCallback = func(entry *resolve.HostEntry) {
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

	runner, err := subrunner.NewRunner(opts)
	if err != nil {
		return fmt.Errorf("create subfinder runner: %w", err)
	}
	if _, err := runner.EnumerateSingleDomainWithCtx(ctx, q.Domain, nil); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("enumerate %s: %w", q.Domain, err)
	}
	mu.Lock()
	defer mu.Unlock()
	return emitErr
}
