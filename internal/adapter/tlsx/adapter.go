package tlsx

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/projectdiscovery/fastdialer/fastdialer"
	"github.com/projectdiscovery/goflags"
	"github.com/projectdiscovery/gologger"
	"github.com/projectdiscovery/gologger/levels"
	"github.com/projectdiscovery/tlsx/pkg/tlsx"
	"github.com/projectdiscovery/tlsx/pkg/tlsx/clients"

	"github.com/xyuxu/xlens/internal/adapter/adapterpool"
	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/netx"
)

type Config struct {
	Timeout     time.Duration
	Retries     int
	Concurrency int
}

type Adapter struct {
	cfg  Config
	log  *slog.Logger
	svcs *adapterpool.Pool[*tlsx.Service]
}

var silenceOnce sync.Once

func New(cfg Config, log *slog.Logger) (*Adapter, error) {
	if cfg.Timeout <= 0 {
		cfg.Timeout = 10 * time.Second
	}
	if cfg.Retries == 0 {
		cfg.Retries = 2
	}
	if cfg.Concurrency <= 0 {
		cfg.Concurrency = 16
	}
	if log == nil {
		log = slog.Default()
	}
	silenceOnce.Do(func() {
		gologger.DefaultLogger.SetMaxLevel(levels.LevelError)
	})
	// Validate the tlsx service builds at startup; pooled instances are
	// created lazily per (mode, sni, timeout) so jobs stop rebuilding them
	// on every call (architecture §12.3).
	if _, err := tlsx.New(&clients.Options{
		Timeout:     int(cfg.Timeout.Seconds()),
		Retries:     cfg.Retries,
		ScanMode:    "auto",
		Ports:       goflags.StringSlice{"443"},
		ProbeStatus: true,
	}); err != nil {
		return nil, fmt.Errorf("create tlsx service: %w", err)
	}
	return &Adapter{cfg: cfg, log: log, svcs: adapterpool.New[*tlsx.Service]()}, nil
}

func (a *Adapter) Inspect(ctx context.Context, q capability.TLSQuery, emit func(capability.TLSResult) error) error {
	mode := q.Mode
	if mode == "" {
		mode = "auto"
	}
	timeout := a.cfg.Timeout
	if q.Timeout > 0 {
		timeout = q.Timeout
	}
	rules, guarded := netx.RulesFromContext(ctx)
	poolKey := mode + "|" + q.SNI + "|" + timeout.String() + "|" + rules.Key
	item, err := a.svcs.Acquire(poolKey, func() (*tlsx.Service, error) {
		opts := &clients.Options{
			Timeout:     int(timeout.Seconds()),
			Retries:     a.cfg.Retries,
			ScanMode:    mode,
			Ports:       goflags.StringSlice{"443"},
			ProbeStatus: true,
		}
		if q.SNI != "" {
			opts.ServerName = goflags.StringSlice{q.SNI}
		}
		if guarded {
			dialerOpts := fastdialer.DefaultOptions
			dialerOpts.DialerTimeout = timeout
			dialerOpts.OnValidateTarget = func(hostname, ip, port string) error {
				return validateTLSAddress(rules, hostname, ip, port)
			}
			fd, err := fastdialer.NewDialer(dialerOpts)
			if err != nil {
				return nil, fmt.Errorf("create guarded TLS dialer: %w", err)
			}
			opts.Fastdialer = fd
		}
		return tlsx.New(opts)
	})
	if err != nil {
		return fmt.Errorf("create tlsx service: %w", err)
	}
	svc := item.Val
	defer a.svcs.Release(item)

	hosts := make([]hostPort, 0, len(q.Hosts))
	for _, raw := range q.Hosts {
		hp, ok := parseHostPort(raw)
		if !ok {
			continue
		}
		hosts = append(hosts, hp)
	}
	if len(hosts) == 0 {
		return fmt.Errorf("tlsx got no valid hosts")
	}

	concurrency := q.Concurrency
	if concurrency <= 0 {
		concurrency = a.cfg.Concurrency
	}
	if concurrency > len(hosts) {
		concurrency = len(hosts)
	}

	jobs := make(chan hostPort)
	var wg sync.WaitGroup
	var emitMu sync.Mutex
	emitErr := error(nil)
	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() {
				if r := recover(); r != nil {
					a.log.Error("tlsx worker panic", "panic", r)
					emitMu.Lock()
					if emitErr == nil {
						emitErr = fmt.Errorf("tlsx panic: %v", r)
					}
					emitMu.Unlock()
				}
			}()
			for hp := range jobs {
				if ctx.Err() != nil {
					return
				}
				res, err := a.connect(ctx, svc, hp)
				if err != nil || res == nil {
					continue
				}
				result := toTLSResult(hp, res)
				emitMu.Lock()
				if emitErr == nil {
					if err := emit(result); err != nil {
						emitErr = err
					}
				}
				emitMu.Unlock()
			}
		}()
	}
	for _, hp := range hosts {
		if ctx.Err() != nil {
			break
		}
		select {
		case jobs <- hp:
		case <-ctx.Done():
			close(jobs)
			wg.Wait()
			return ctx.Err()
		}
	}
	close(jobs)
	wg.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	emitMu.Lock()
	defer emitMu.Unlock()
	return emitErr
}

func validateTLSAddress(rules netx.Rules, hostname, ip, port string) error {
	if rules.AllowHost != nil && !rules.AllowHost(net.JoinHostPort(hostname, port)) {
		return netx.DestinationDenied
	}
	addr, err := netip.ParseAddr(ip)
	if err != nil || (rules.AllowIP != nil && !rules.AllowIP(addr.Unmap())) {
		return netx.DestinationDenied
	}
	return nil
}

func (a *Adapter) connect(ctx context.Context, svc *tlsx.Service, hp hostPort) (*clients.Response, error) {
	type out struct {
		resp *clients.Response
		err  error
	}
	ch := make(chan out, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				ch <- out{nil, fmt.Errorf("tlsx connect panic: %v", r)}
			}
		}()
		resp, err := svc.ConnectWithOptions(hp.host, hp.ip, hp.port, clients.ConnectOptions{})
		ch <- out{resp, err}
	}()
	select {
	case o := <-ch:
		return o.resp, o.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

type hostPort struct {
	host string
	ip   string
	port string
}

func parseHostPort(raw string) (hostPort, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return hostPort{}, false
	}
	host := raw
	port := "443"
	if strings.Contains(raw, ":") {
		h, p, err := net.SplitHostPort(raw)
		if err != nil {
			return hostPort{}, false
		}
		host, port = h, p
	}
	hp := hostPort{host: strings.ToLower(host), ip: "", port: port}
	return hp, true
}

func toTLSResult(hp hostPort, resp *clients.Response) capability.TLSResult {
	out := capability.TLSResult{
		Host:              hp.host,
		IP:                hp.ip,
		Port:              hp.port,
		CN:                resp.SubjectCN,
		SANs:              resp.SubjectAN,
		IssuerCN:          resp.IssuerCN,
		IssuerDN:          resp.IssuerDN,
		NotBefore:         resp.NotBefore,
		NotAfter:          resp.NotAfter,
		FingerprintSHA256: resp.FingerprintHash.SHA256,
		TLSVersion:        resp.Version,
		Cipher:            resp.Cipher,
		JarmHash:          resp.JarmHash,
		Ja3Hash:           resp.Ja3Hash,
		SelfSigned:        resp.SelfSigned,
		Expired:           resp.Expired,
	}
	for _, d := range resp.Domains {
		if d != "" {
			out.SANs = append(out.SANs, d)
		}
	}
	return out
}
