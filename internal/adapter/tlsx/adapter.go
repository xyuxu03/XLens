package tlsx

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/projectdiscovery/goflags"
	"github.com/projectdiscovery/gologger"
	"github.com/projectdiscovery/gologger/levels"
	"github.com/projectdiscovery/tlsx/pkg/tlsx"
	"github.com/projectdiscovery/tlsx/pkg/tlsx/clients"

	"github.com/xyuxu/xlens/internal/capability"
)

type Config struct {
	Timeout     time.Duration
	Retries     int
	Concurrency int
}

type Adapter struct {
	cfg Config
	log *slog.Logger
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
	opts := &clients.Options{
		Timeout:     int(cfg.Timeout.Seconds()),
		Retries:     cfg.Retries,
		ScanMode:    "auto",
		Ports:       goflags.StringSlice{"443"},
		ProbeStatus: true,
	}
	if _, err := tlsx.New(opts); err != nil {
		return nil, fmt.Errorf("create tlsx service: %w", err)
	}
	return &Adapter{cfg: cfg, log: log}, nil
}

func (a *Adapter) Inspect(ctx context.Context, q capability.TLSQuery, emit func(capability.TLSResult) error) error {
	mode := q.Mode
	if mode == "" {
		mode = "auto"
	}
	opts := &clients.Options{
		Timeout:     int(a.cfg.Timeout.Seconds()),
		Retries:     a.cfg.Retries,
		ScanMode:    mode,
		Ports:       goflags.StringSlice{"443"},
		ProbeStatus: true,
	}
	if q.SNI != "" {
		opts.ServerName = goflags.StringSlice{q.SNI}
	}
	if q.Timeout > 0 {
		opts.Timeout = int(q.Timeout.Seconds())
	}
	svc, err := tlsx.New(opts)
	if err != nil {
		return fmt.Errorf("create tlsx service: %w", err)
	}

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

func (a *Adapter) connect(ctx context.Context, svc *tlsx.Service, hp hostPort) (*clients.Response, error) {
	type out struct {
		resp *clients.Response
		err  error
	}
	ch := make(chan out, 1)
	go func() {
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
