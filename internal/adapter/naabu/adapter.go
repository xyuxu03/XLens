package naabu

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/projectdiscovery/goflags"
	"github.com/projectdiscovery/gologger"
	"github.com/projectdiscovery/gologger/levels"
	nresult "github.com/projectdiscovery/naabu/v2/pkg/result"
	nrunner "github.com/projectdiscovery/naabu/v2/pkg/runner"
	nscan "github.com/projectdiscovery/naabu/v2/pkg/scan"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/netx"
)

type Config struct {
	Rate     int
	Retries  int
	Timeout  time.Duration
	ScanType string
}

type Adapter struct {
	cfg Config
	log *slog.Logger
}

var silenceOnce sync.Once

func New(cfg Config, log *slog.Logger) *Adapter {
	if cfg.Rate <= 0 {
		cfg.Rate = 1000
	}
	if cfg.Retries <= 0 {
		cfg.Retries = 2
	}
	// Timeout is the PER-PORT connect timeout, not the job budget (the job
	// budget is enforced by the executor ctx). A minutes-scale value here
	// makes every firewall-DROPped port stall the whole scan for minutes.
	if cfg.Timeout <= 0 {
		cfg.Timeout = 3 * time.Second
	}
	if cfg.ScanType == "" {
		cfg.ScanType = nrunner.ConnectScan
	}
	if log == nil {
		log = slog.Default()
	}
	silenceOnce.Do(func() {
		gologger.DefaultLogger.SetMaxLevel(levels.LevelError)
	})
	return &Adapter{cfg: cfg, log: log}
}

func (a *Adapter) Scan(ctx context.Context, q capability.PortScanQuery, emit func(capability.PortResult) error) error {
	rules, _ := netx.RulesFromContext(ctx)
	targets, namesByIP := resolvePortTargetsWithRules(ctx, q.Targets, net.DefaultResolver.LookupIPAddr, rules)
	if len(targets) == 0 {
		return nil
	}
	scanType := q.Mode
	if scanType == "" {
		scanType = a.cfg.ScanType
	}
	ports := q.Ports
	if ports == "" && q.TopPorts == "" {
		ports = "80,443"
	}
	opts := &nrunner.Options{
		Host:          goflags.StringSlice(targets),
		Ports:         ports,
		TopPorts:      q.TopPorts,
		ScanType:      scanType,
		Rate:          a.cfg.Rate,
		Retries:       a.cfg.Retries,
		Timeout:       a.cfg.Timeout,
		DisableStdout: true,
		Interface:     "",
	}
	// Outbound proxy (ADR 0008): naabu's connect mode supports socks5 only;
	// http proxies and SYN mode cannot traverse a proxy and run directly.
	if q.Proxy != "" {
		switch {
		case netx.Scheme(q.Proxy) != "socks5":
			a.log.Warn("naabu proxy requires socks5; port scan runs directly", "scheme", netx.Scheme(q.Proxy))
		case scanType == nscan.TypeSyn:
			a.log.Warn("SYN scan cannot traverse a proxy; port scan runs directly")
		default:
			if u, perr := url.Parse(q.Proxy); perr == nil && u.Host != "" {
				opts.Proxy = u.Host
				if u.User != nil {
					auth := u.User.Username()
					if pw, set := u.User.Password(); set {
						auth += ":" + pw
					}
					if auth != "" {
						opts.ProxyAuth = auth
					}
				}
			}
		}
	}
	if q.Rate > 0 {
		opts.Rate = q.Rate
	}
	// NOTE: q.Timeout (the stage/job budget) is deliberately NOT mapped onto
	// naabu's per-port Timeout — that would turn every filtered port into a
	// minutes-long stall. The job budget is enforced by ctx above.

	scanCtx, stopScan := context.WithCancel(ctx)
	defer stopScan()
	var emitMu sync.Mutex
	var emitErr error
	opts.OnResult = func(hr *nresult.HostResult) {
		if hr == nil {
			return
		}
		emitMu.Lock()
		defer emitMu.Unlock()
		if emitErr != nil {
			return
		}
		for _, p := range hr.Ports {
			if p == nil {
				continue
			}
			r := capability.PortResult{
				IP:    hr.IP,
				Port:  p.Port,
				Proto: p.Protocol.String(),
				TLS:   p.TLS, //nolint:staticcheck // deprecated upstream field, passthrough only
			}
			// hr.Host mirrors the scan target: a domain name when the scan
			// input was a domain (target-set edge), the IP itself for IP
			// inputs. Carry only genuine names downstream so probe/TLS
			// stages can use SNI/Host headers.
			if h := strings.TrimSpace(hr.Host); h != "" && h != hr.IP && net.ParseIP(h) == nil {
				r.Host = h
			}
			if r.Host == "" {
				r.Host = namesByIP[hr.IP]
			}
			if err := emit(r); err != nil {
				emitErr = err
				stopScan()
				return
			}
		}
	}

	r, err := nrunner.NewRunner(opts)
	if err != nil {
		return fmt.Errorf("create naabu runner: %w", err)
	}
	defer func() { _ = r.Close() }()

	done := make(chan error, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				a.log.Error("naabu panic", "panic", r)
				done <- fmt.Errorf("naabu panic: %v", r)
			}
		}()
		done <- r.RunEnumeration(scanCtx)
	}()
	select {
	case err := <-done:
		if ctx.Err() != nil {
			return ctx.Err()
		}
		emitMu.Lock()
		emitFailure := emitErr
		emitMu.Unlock()
		if emitFailure != nil {
			return emitFailure
		}
		if err != nil {
			return fmt.Errorf("naabu scan: %w", err)
		}
		return nil
	case <-ctx.Done():
		stopScan()
		_ = r.Close()
		<-done
		return ctx.Err()
	}
}

// resolvePortTargets keeps naabu independent from its built-in DNS path.
// Public UDP resolvers are unavailable in some deployments, while the Go
// system resolver works. The original DNS name is retained for vhost/SNI.
// Unresolvable names are skipped; an empty batch is not a scan failure.
func resolvePortTargets(ctx context.Context, targets []string, lookup func(context.Context, string) ([]net.IPAddr, error)) ([]string, map[string]string) {
	return resolvePortTargetsWithRules(ctx, targets, lookup, netx.Rules{})
}

func resolvePortTargetsWithRules(ctx context.Context, targets []string, lookup func(context.Context, string) ([]net.IPAddr, error), rules netx.Rules) ([]string, map[string]string) {
	if rules.LookupIPAddr == nil {
		rules.LookupIPAddr = lookup
	}
	seen := map[string]bool{}
	namesByIP := map[string]string{}
	out := make([]string, 0, len(targets))
	add := func(ip, name string) {
		if ip == "" || seen[ip] {
			return
		}
		seen[ip] = true
		out = append(out, ip)
		if net.ParseIP(name) == nil {
			namesByIP[ip] = name
		}
	}
	for _, target := range targets {
		target = strings.TrimSpace(target)
		if target == "" {
			continue
		}
		if _, _, err := net.ParseCIDR(target); err == nil || isIPRange(target) {
			if rules.AllowHost == nil || rules.AllowHost(target) {
				add(target, target)
			}
			continue
		}
		queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		records, err := netx.ResolveAllowed(queryCtx, net.JoinHostPort(strings.Trim(target, "[]"), "0"), rules)
		cancel()
		if err != nil {
			continue
		}
		for _, record := range records {
			add(record.IP.String(), target)
		}
	}
	return out, namesByIP
}

func isIPRange(target string) bool {
	parts := strings.Split(target, "-")
	return len(parts) == 2 && net.ParseIP(parts[0]) != nil && net.ParseIP(parts[1]) != nil
}
