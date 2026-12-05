// Package brutusx wraps praetorian-inc/brutus as the platform's weak-password
// credential brute engine (ADR 0006 capability seam). Fingerprinted services
// (fingerprintx service names) are mapped onto brutus protocol plugins and
// brute-forced with the platform "weak-password" dictionary loaded from the
// dictionary service via the CredentialSource seam.
//
// Engines are excluded on purpose: browser/rdp require an external
// Chrome/WASM runtime and are never mapped (the pipeline cannot assume a
// browser host), and fingerprintx's TLS-wrapped siblings (imaps/pop3s/smtps/
// ldaps) have no brutus plugin — unmapped services are skipped with a debug
// log instead of failing the batch.
package brutusx

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	brutus "github.com/praetorian-inc/brutus/pkg/brutus"
	_ "github.com/praetorian-inc/brutus/pkg/builtins" // registers every built-in protocol plugin

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/netx"
)

// protocolByService maps fingerprintx service names (lowercase) onto brutus
// protocol plugin names. The mapped values are verified against the engine
// registry by TestProtocolMappingCoversRegistry — browser/rdp stay unmapped
// by design (external Chrome/WASM runtime), and keys fingerprintx cannot
// produce (mongodb, cassandra, couchdb, elasticsearch, influxdb, neo4j,
// winrm(s), oracle) still accept direct BruteTarget inputs (MCP/tools).
var protocolByService = map[string]string{
	"ssh":           "ssh",
	"mysql":         "mysql",
	"postgresql":    "postgresql",
	"mssql":         "mssql",
	"redis":         "redis",
	"ftp":           "ftp",
	"smb":           "smb",
	"mongodb":       "mongodb",
	"ldap":          "ldap",
	"vnc":           "vnc",
	"smtp":          "smtp",
	"pop3":          "pop3",
	"imap":          "imap",
	"telnet":        "telnet",
	"cassandra":     "cassandra",
	"couchdb":       "couchdb",
	"elasticsearch": "elasticsearch",
	"influxdb":      "influxdb",
	"neo4j":         "neo4j",
	"oracle":        "oracle",
	"snmp":          "snmp",
	"winrm":         "winrm",
	"winrms":        "winrms",
	// HTTP family: brutus's http/https plugins probe HTTP Basic auth only.
	"http":  "http",
	"https": "https",
}

// maxCredentialLength bounds a dictionary entry the adapter will attempt:
// weak-password dictionaries carry short secrets, and a pathological entry
// would both inflate the attempt matrix and exceed the secret-asset value
// bound (asset.Normalize rejects >512 chars).
const maxCredentialLength = 128

// maxBannerLength bounds the banner carried on a result (service banners are
// reconnaissance context, never credential material).
const maxBannerLength = 256

// MappedServices returns the fingerprintx service names the adapter maps
// onto brutus plugins (sorted for deterministic output).
func MappedServices() []string {
	out := make([]string, 0, len(protocolByService))
	for svc := range protocolByService {
		out = append(out, svc)
	}
	sort.Strings(out)
	return out
}

// CredentialSource is the weak-password dictionary read seam (the platform
// dictionary service adapter closure satisfies it at wiring time; tests
// inject fakes). The engine package must never import the dictionary service
// directly.
type CredentialSource interface {
	CredentialLists(ctx context.Context) (usernames, passwords []string, err error)
}

type Config struct {
	// Timeout is the per-credential attempt timeout ceiling. Zero defaults to
	// 10s (brutus default); a smaller query timeout wins.
	Timeout time.Duration
	// Threads is the per-target engine worker count. Zero defaults to 5 (the
	// ModeCautious preset: account-lockout friendly).
	Threads int
	// RateLimit caps per-target requests per second (0 = engine default).
	RateLimit float64
	// MaxAttempts caps password attempts per username (0 = engine default).
	MaxAttempts int
	// TargetConcurrency bounds how many targets are brute-forced in parallel.
	// Zero defaults to 4 (the engine already runs Threads workers per target).
	TargetConcurrency int
	// MaxResults caps the hits emitted per job; reaching the cap stops the
	// batch with a truncation warning (0 = default 100).
	MaxResults int
}

type Adapter struct {
	cfg Config
	src CredentialSource
	log *slog.Logger

	// lastUsers/lastPass cache the most recent dictionary load so Configured
	// can answer without a second read; Brute reloads per job so console
	// edits apply to the next job without a restart.
	mu        sync.Mutex
	lastUsers []string
	lastPass  []string
	loaded    bool
}

// New builds the adapter. src may be nil in tests that inject credentials
// via the query; a nil logger falls back to the default.
func New(cfg Config, src CredentialSource, log *slog.Logger) *Adapter {
	if cfg.Timeout <= 0 {
		cfg.Timeout = 10 * time.Second
	}
	if cfg.Threads <= 0 {
		cfg.Threads = 5 // brutus ModeCautious preset
	}
	if cfg.TargetConcurrency <= 0 {
		cfg.TargetConcurrency = 4
	}
	if cfg.MaxResults <= 0 {
		cfg.MaxResults = 100
	}
	if log == nil {
		log = slog.Default()
	}
	return &Adapter{cfg: cfg, src: src, log: log}
}

// load reads the weak-password dictionary and caches the result.
func (a *Adapter) load(ctx context.Context) (users, passes []string, err error) {
	if a.src == nil {
		return nil, nil, nil
	}
	users, passes, err = a.src.CredentialLists(ctx)
	if err != nil {
		return nil, nil, err
	}
	a.mu.Lock()
	a.lastUsers, a.lastPass, a.loaded = users, passes, true
	a.mu.Unlock()
	return users, passes, nil
}

// cached returns the most recent dictionary load. The first call performs
// the load itself (bounded background context — Configured has no job ctx).
func (a *Adapter) cached() (users, passes []string) {
	a.mu.Lock()
	if a.loaded {
		u, p := a.lastUsers, a.lastPass
		a.mu.Unlock()
		return u, p
	}
	a.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	u, p, err := a.load(ctx)
	if err != nil {
		// A dictionary read failure is not a brute failure: the stage is
		// simply not configured (the executor skips; the error stays visible
		// in the debug log).
		a.log.Debug("weak-password dictionary load failed", "err", err)
		return nil, nil
	}
	return u, p
}

// Configured reports whether the weak-password dictionary currently yields
// at least one username AND password (capability.CredentialBruter seam).
func (a *Adapter) Configured() bool {
	users, passes := a.cached()
	return len(users) > 0 && len(passes) > 0
}

// bruteStats aggregates per-job counters (never carries credential material).
type bruteStats struct {
	targets   atomic.Int64
	skipped   atomic.Int64
	errors    atomic.Int64
	emitted   atomic.Int64
	truncated atomic.Bool
}

// Brute runs the credential brute over the query's targets. Per-target
// connection errors are counted, not fatal (a dead host must not interrupt
// the batch); only context cancellation and emit failures return an error.
// Only Success results are emitted; Indeterminate attempts are logged for
// re-testing.
func (a *Adapter) Brute(ctx context.Context, q capability.BruteQuery, emit func(capability.BruteResult) error) error {
	users, passes := q.Usernames, q.Passwords
	if len(users) == 0 || len(passes) == 0 {
		var err error
		users, passes, err = a.load(ctx)
		if err != nil {
			return fmt.Errorf("load weak-password dictionary: %w", err)
		}
	}
	// Empty dictionary clears the attempt matrix: the stage skips naturally
	// (same contract as the subdomain/fuzz dictionary wrappers).
	if len(users) == 0 || len(passes) == 0 {
		a.log.Debug("weak-password dictionary empty; brute skipped")
		return nil
	}
	users, passes = sanitize(users), sanitize(passes)
	if len(users) == 0 || len(passes) == 0 {
		a.log.Debug("weak-password dictionary empty after sanitizing; brute skipped")
		return nil
	}

	// Per-credential timeout: the query timeout is a job/stage budget, so a
	// larger value must not turn every attempt into a stage-length hang —
	// only a tighter bound wins over the adapter ceiling.
	timeout := a.cfg.Timeout
	if q.Timeout > 0 && q.Timeout < timeout {
		timeout = q.Timeout
	}
	threads := a.cfg.Threads
	if q.Threads > 0 {
		threads = q.Threads
	}
	rateLimit := a.cfg.RateLimit
	if q.RateLimit > 0 {
		rateLimit = q.RateLimit
	}
	maxAttempts := a.cfg.MaxAttempts
	if q.MaxAttempts > 0 {
		maxAttempts = q.MaxAttempts
	}

	var stats bruteStats
	// Worker pool over targets (the fingerprintx adapter pattern): bounded
	// fan-out, fail-fast on emit errors/cancellation, per-target errors are
	// expected noise.
	workCtx, stopWork := context.WithCancel(ctx)
	defer stopWork()
	targets := make(chan capability.BruteTarget)
	var wg sync.WaitGroup
	var errMu sync.Mutex
	var runErr error
	fail := func(err error) {
		errMu.Lock()
		if runErr == nil {
			runErr = err
		}
		errMu.Unlock()
		stopWork()
	}
	for range a.cfg.TargetConcurrency {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() {
				if r := recover(); r != nil {
					a.log.Error("brutusx worker panic", "panic", r)
					fail(fmt.Errorf("brutusx panic: %v", r))
				}
			}()
			for t := range targets {
				if workCtx.Err() != nil {
					return
				}
				if stats.emitted.Load() >= int64(a.cfg.MaxResults) {
					if stats.truncated.CompareAndSwap(false, true) {
						slog.Warn("brute hits truncated by per-job bound",
							"emitted", stats.emitted.Load(),
							"targets_attempted", stats.targets.Load(),
							"bound", a.cfg.MaxResults,
							"action", "split the batch or raise adapters.brutusx.max_results",
						)
					}
					stopWork()
					return
				}
				if err := a.bruteTarget(workCtx, q, t, users, passes, timeout, threads, rateLimit, maxAttempts, emit, &stats); err != nil {
					var emitErr *bruteEmitError
					if errors.As(err, &emitErr) {
						fail(emitErr.err)
						return
					}
					if ctx.Err() == nil {
						// Per-target errors are expected (refused/dead host,
						// egress denial); only cancellation and output
						// failures bubble out.
						a.log.Debug("brute target failed", "host", t.Host, "port", t.Port, "service", t.Service, "err", err)
					}
				}
			}
		}()
	}

feed:
	for _, t := range q.Targets {
		if t.Host == "" || t.Port <= 0 {
			continue
		}
		if _, ok := protocolByService[strings.ToLower(strings.TrimSpace(t.Service))]; !ok {
			stats.skipped.Add(1)
			a.log.Debug("brute skipped: no brutus protocol mapping for service",
				"service", t.Service, "host", t.Host, "port", t.Port)
			continue
		}
		select {
		case targets <- t:
		case <-workCtx.Done():
			break feed
		}
	}
	close(targets)
	wg.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	errMu.Lock()
	defer errMu.Unlock()
	return runErr
}

type bruteEmitError struct{ err error }

func (e *bruteEmitError) Error() string { return e.err.Error() }
func (e *bruteEmitError) Unwrap() error { return e.err }

// buildEngineConfig maps the query/target onto the engine's Config (pure —
// unit-testable without touching the network). Cautious mode + a small
// dictionary keep the attempt matrix lockout-aware; TLS verification is off
// like every other service-directed engine (self-signed defaults everywhere);
// Verbose stays false so the engine's stderr stays silent (only panic
// recovery prints).
func buildEngineConfig(q capability.BruteQuery, target, proto string, users, passes []string, timeout time.Duration, threads int, rateLimit float64, maxAttempts int) *brutus.Config {
	return &brutus.Config{
		Target:      target,
		Protocol:    proto,
		Usernames:   users,
		Passwords:   passes,
		Timeout:     timeout,
		Threads:     threads,
		RateLimit:   rateLimit,
		MaxAttempts: maxAttempts,
		Mode:        brutus.ModeCautious,
		TLSMode:     "disable",
		ProxyURL:    q.Proxy,
	}
}

// bruteTarget brute-forces one host:port with the mapped protocol plugin.
func (a *Adapter) bruteTarget(
	ctx context.Context,
	q capability.BruteQuery,
	t capability.BruteTarget,
	users, passes []string,
	timeout time.Duration,
	threads int,
	rateLimit float64,
	maxAttempts int,
	emit func(capability.BruteResult) error,
	stats *bruteStats,
) error {
	proto := protocolByService[strings.ToLower(strings.TrimSpace(t.Service))]
	host := t.Host
	target := net.JoinHostPort(t.Host, strconv.Itoa(t.Port))
	// Egress pinning (fingerprintx precedent): the engine owns package-level
	// dialers with no hook, so the guarded rules are enforced by resolving
	// through netx and pinning the validated address — the engine cannot
	// perform a second, unrestricted DNS resolution. IP-literal targets (the
	// normal case, from fingerprint results) pass through the same validated
	// path.
	if rules, guarded := netx.RulesFromContext(ctx); guarded {
		records, err := netx.ResolveAllowed(ctx, target, rules)
		if err != nil {
			return err
		}
		_, port, err := net.SplitHostPort(target)
		if err != nil {
			return err
		}
		host = records[0].IP.String()
		target = net.JoinHostPort(host, port)
	}

	cfg := buildEngineConfig(q, target, proto, users, passes, timeout, threads, rateLimit, maxAttempts)
	stats.targets.Add(1)

	// StopOnSuccess: brutus collects results without streaming, so the only
	// way to stop the remaining attempts after a valid credential is to
	// cancel the per-target context. The wrapper plugin cancels on success.
	tctx, cancel := context.WithCancel(ctx)
	defer cancel()
	plug, err := brutus.GetPlugin(proto)
	if err != nil {
		// Registry drift (a mapped name lost its plugin): skip the target.
		return fmt.Errorf("resolve brutus plugin %q: %w", proto, err)
	}
	cfg.Plugin = plug
	if q.StopOnSuccess {
		// The wrapper cancels the per-target context on the first valid
		// credential: brutus collects results without streaming, so
		// cancellation is the only way to stop the remaining attempts.
		cfg.Plugin = &stopPlugin{Plugin: plug, onSuccess: cancel}
	}

	results, err := brutus.BruteWithContext(tctx, cfg)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("brute %s %s: %w", proto, target, err)
	}
	for _, r := range results {
		switch {
		case r.Success:
			res := capability.BruteResult{
				Host:     host,
				Port:     t.Port,
				Service:  t.Service,
				Username: r.Username,
				Password: r.Password,
				Banner:   truncate(r.Banner, maxBannerLength),
				Duration: r.Duration,
			}
			if stats.emitted.Add(1) > int64(a.cfg.MaxResults) {
				// The bound is re-checked by the feed loop; this hit still
				// emits (it happened) and the next target aborts.
				stats.truncated.CompareAndSwap(false, true)
			}
			if err := emit(res); err != nil {
				return &bruteEmitError{err: err}
			}
		case r.Indeterminate:
			// The engine could not produce a clean/dirty verdict — keep it
			// observable for re-testing without inventing a finding.
			a.log.Debug("brute attempt indeterminate",
				"service", t.Service, "host", host, "port", t.Port, "err", r.Error)
		case r.Error != nil:
			stats.errors.Add(1) // counted, never fatal for the batch
		}
	}
	return nil
}

// stopPlugin wraps the resolved engine plugin so the first valid credential
// cancels the per-target context (BruteQuery.StopOnSuccess). The engine
// shares ONE plugin instance across its worker goroutines, so the wrapper
// must be safe for concurrent use (sync.Once) and forward the
// unauthenticated-access pre-check to the underlying plugin.
type stopPlugin struct {
	brutus.Plugin
	onSuccess func()
	once      sync.Once
}

func (p *stopPlugin) Test(ctx context.Context, target, username, password string, timeout time.Duration, pluginCfg brutus.PluginConfig) *brutus.Result {
	r := p.Plugin.Test(ctx, target, username, password, timeout, pluginCfg)
	if r != nil && r.Success {
		p.once.Do(p.onSuccess)
	}
	return r
}

// CheckUnauth forwards the engine's unauthenticated-access probe (the worker
// pool type-asserts the WRAPPER, so the wrapper must carry the hook).
func (p *stopPlugin) CheckUnauth(ctx context.Context, target string, timeout time.Duration, pluginCfg brutus.PluginConfig) *brutus.Result {
	if c, ok := p.Plugin.(brutus.UnauthChecker); ok {
		return c.CheckUnauth(ctx, target, timeout, pluginCfg)
	}
	return nil
}

// sanitize trims entries and drops empties plus pathological lengths.
func sanitize(in []string) []string {
	out := make([]string, 0, len(in))
	seen := make(map[string]struct{}, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || len(s) > maxCredentialLength {
			continue
		}
		if _, dup := seen[s]; dup {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
