// Package fingerprintx wraps praetorian-inc/fingerprintx as the platform's
// service fingerprinting engine (ADR 0006 capability seam): non-HTTP protocol
// identification on discovered open ports. HTTP-family results are dropped
// downstream (http_probe + wappalyzergo own the web identity) — see the
// service_fingerprint reducer.
package fingerprintx

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	fpx "github.com/praetorian-inc/fingerprintx/pkg/plugins"
	fpxscan "github.com/praetorian-inc/fingerprintx/pkg/scan"

	"github.com/xyuxu/xlens/internal/capability"
)

type Config struct {
	// Timeout is the per-target handshake timeout. Zero defaults to 5s.
	Timeout time.Duration
	// Concurrency bounds the per-query worker pool. Zero defaults to 25.
	Concurrency int
	// Verbose forwards engine diagnostics to stderr (tests).
	Verbose bool
}

type Adapter struct {
	cfg Config
	log *slog.Logger
}

// New builds the adapter. Nil logger falls back to the default.
func New(cfg Config, log *slog.Logger) *Adapter {
	if cfg.Timeout <= 0 {
		cfg.Timeout = 5 * time.Second
	}
	if cfg.Concurrency <= 0 {
		cfg.Concurrency = 25
	}
	if log == nil {
		log = slog.Default()
	}
	return &Adapter{cfg: cfg, log: log}
}

// Fingerprint identifies services on the query's host:port targets. Failed
// or unidentified targets are skipped (a closed or unrecognized port is not
// an error); the query fails only on context cancellation.
func (a *Adapter) Fingerprint(ctx context.Context, q capability.FingerprintQuery, emit func(capability.FingerprintResult) error) error {
	if q.Proxy != "" {
		// ADR 0008: the proxy is honored for engines that support dial
		// injection. fingerprintx owns a package-level dialer with no hook:
		// connections go direct (naabu non-socks5 precedent) and the scan-side
		// egress guard still applies (exec layer).
		a.log.Warn("fingerprintx engine has no proxy support; scanning directly", "proxy", q.Proxy)
	}

	timeout := q.Timeout
	if timeout <= 0 {
		timeout = a.cfg.Timeout
	}
	cfg := fpxscan.Config{DefaultTimeout: timeout, Verbose: a.cfg.Verbose}

	workers := q.Concurrency
	if workers <= 0 {
		workers = a.cfg.Concurrency
	}

	targets := make(chan string)
	var wg sync.WaitGroup
	var failure atomic.Bool
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() {
				if r := recover(); r != nil {
					a.log.Error("fingerprintx worker panic", "panic", r)
					failure.Store(true)
				}
			}()
			for t := range targets {
				if ctx.Err() != nil {
					failure.Store(true)
					continue
				}
				if err := a.scanOne(ctx, cfg, t, emit); err != nil && ctx.Err() == nil {
					// Per-target errors are expected (refused/reset/garbage
					// banners); only cancellation bubbles out.
					a.log.Debug("fingerprint target failed", "target", t, "err", err)
				}
			}
		}()
	}

	for _, t := range q.Targets {
		select {
		case targets <- t:
		case <-ctx.Done():
			close(targets)
			wg.Wait()
			return ctx.Err()
		}
	}
	close(targets)
	wg.Wait()
	if failure.Load() {
		return ctx.Err()
	}
	return nil
}

// scanOne fingerprints a single host:port and emits the identified service.
func (a *Adapter) scanOne(ctx context.Context, cfg fpxscan.Config, target string, emit func(capability.FingerprintResult) error) error {
	ap, err := parseTarget(target)
	if err != nil {
		return err
	}
	res, err := cfg.SimpleScanTarget(fpx.Target{Address: ap})
	if err != nil {
		return err
	}
	if res == nil {
		return nil // unidentified port: not an error
	}
	out := capability.FingerprintResult{
		IP:        res.IP,
		Port:      res.Port,
		Protocol:  res.Protocol,
		Transport: res.Transport,
		TLS:       res.TLS,
		Version:   res.Version,
	}
	// The banner is the one metadata field shared by most protocol payloads
	// (ssh/telnet/ftp/smtp/...); extract it generically without per-plugin
	// switches.
	if len(res.Raw) > 0 {
		var meta struct {
			Banner string `json:"banner"`
		}
		if json.Unmarshal(res.Raw, &meta) == nil && meta.Banner != "" {
			out.Banner = meta.Banner
		}
	}
	if out.IP == "" {
		out.IP = ap.Addr().String()
	}
	return emit(out)
}

func parseTarget(target string) (netip.AddrPort, error) {
	host, portStr, err := net.SplitHostPort(target)
	if err != nil {
		return netip.AddrPort{}, fmt.Errorf("parse target %q: %w", target, err)
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return netip.AddrPort{}, fmt.Errorf("parse target host %q: %w", host, err)
	}
	p, err := strconv.ParseUint(portStr, 10, 16)
	if err != nil || p == 0 {
		return netip.AddrPort{}, fmt.Errorf("bad target port %q", portStr)
	}
	return netip.AddrPortFrom(addr, uint16(p)), nil
}
