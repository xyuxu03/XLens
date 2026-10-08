package httpx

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
	customheader "github.com/projectdiscovery/httpx/common/customheader"
	customport "github.com/projectdiscovery/httpx/common/customports"
	"github.com/projectdiscovery/httpx/runner"
	"github.com/projectdiscovery/tlsx/pkg/tlsx/clients"

	"github.com/xyuxu/xlens/internal/capability"
)

type Config struct {
	Resolvers []string
	Threads   int
	Timeout   time.Duration
}

type Adapter struct {
	cfg Config
	log *slog.Logger
}

var silenceOnce sync.Once

func New(cfg Config, log *slog.Logger) *Adapter {
	if cfg.Threads <= 0 {
		cfg.Threads = 25
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 15 * time.Second
	}
	if log == nil {
		log = slog.Default()
	}
	silenceOnce.Do(func() {
		gologger.DefaultLogger.SetMaxLevel(levels.LevelError)
	})
	return &Adapter{cfg: cfg, log: log}
}

func (a *Adapter) Probe(ctx context.Context, q capability.ProbeQuery, emit func(capability.ProbeResult) error) error {
	ports := q.Ports
	if ports == "" {
		ports = "80,443"
	}
	customPorts := customport.CustomPorts{}
	for _, p := range strings.Split(ports, ",") {
		p = strings.TrimSpace(p)
		if p != "" {
			customPorts = append(customPorts, p)
		}
	}
	opts := &runner.Options{
		InputTargetHost: goflags.StringSlice(q.Targets),
		DisableStdin:    true,
		DisableStdout:   true,
		Threads:         q.Threads,
		Timeout:         int(timeoutSec(q.Timeout, a.cfg.Timeout).Seconds()),
		CustomPorts:     customPorts,
		ExtractTitle:    true,
		StatusCode:      true,
		TechDetect:      q.TechDetect,
		OutputCDN:       "cdn",
		OutputIP:        true,
		OutputCName:     true,
		TLSGrab:         true,
		// ResponseHeadersInStdout (misnamed; it's "populate ResponseHeaders on
		// the Result") is required for r.ResponseHeaders/r.RawHeaders to fill —
		// recon intelligence needs Server/WWW-Authenticate/X-Powered-By etc.
		ResponseHeadersInStdout: true,
		FollowRedirects:         q.FollowRedirects,
		MaxRedirects:            10,
		Silent:                  true,
		Verbose:                 false,
		CustomHeaders:           customheader.CustomHeaders(capability.HeaderPairs(q.Headers)),
		OnResult:                func(result runner.Result) {},
	}
	// Outbound proxy (ADR 0008): httpx honors http:// and socks5:// URLs.
	if q.Proxy != "" {
		opts.Proxy = q.Proxy
	}
	if q.TechDetect {
		opts.CPEDetect = true
	}
	if err := opts.ValidateOptions(); err != nil {
		return fmt.Errorf("validate httpx options: %w", err)
	}
	var emitMu sync.Mutex
	var emitErr error
	opts.OnResult = func(result runner.Result) {
		if result.URL == "" {
			return
		}
		emitMu.Lock()
		defer emitMu.Unlock()
		if emitErr != nil {
			return
		}
		if err := emit(toProbeResult(result)); err != nil {
			emitErr = err
		}
	}
	r, err := runner.New(opts)
	if err != nil {
		return fmt.Errorf("create httpx runner: %w", err)
	}
	defer r.Close()

	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() {
			if r := recover(); r != nil {
				a.log.Error("httpx panic", "panic", r)
				emitMu.Lock()
				if emitErr == nil {
					emitErr = fmt.Errorf("httpx panic: %v", r)
				}
				emitMu.Unlock()
			}
		}()
		r.RunEnumeration()
	}()
	select {
	case <-done:
	case <-ctx.Done():
		r.Interrupt()
		<-done
		return ctx.Err()
	}
	emitMu.Lock()
	defer emitMu.Unlock()
	return emitErr
}

func timeoutSec(q time.Duration, def time.Duration) time.Duration {
	if q <= 0 {
		q = def
	}
	if q < 3*time.Second {
		q = 3 * time.Second
	}
	return q
}

func toProbeResult(r runner.Result) capability.ProbeResult {
	out := capability.ProbeResult{
		Input:           r.Input,
		URL:             r.URL,
		Host:            r.Host,
		HostIP:          r.HostIP,
		Scheme:          r.Scheme,
		Port:            r.Port,
		StatusCode:      r.StatusCode,
		Title:           r.Title,
		WebServer:       r.WebServer,
		ContentLength:   int64(r.ContentLength),
		ResponseTime:    r.ResponseTime,
		Technologies:    r.Technologies,
		CDN:             r.CDN,
		CDNName:         r.CDNName,
		CNAMEs:          r.CNAMEs,
		A:               r.A,
		AAAA:            r.AAAA,
		JarmHash:        r.JarmHash,
		FavIconHash:     r.FavIconMMH3,
		ResponseHeaders: extractKeyHeaders(r.ResponseHeaders),
		FinalURL:        r.FinalURL,
	}
	if r.TLSData != nil {
		out.TLS = tlsFromClients(r.TLSData)
	}
	return out
}

// keyHeaders are the response headers worth persisting for recon reasoning:
// backend identity, auth challenge, redirect target, and the security headers
// that hint at hardening level. Set-Cookie is recorded as a presence flag only
// (value is session material — never stored).
var keyHeaders = []string{
	"Server", "Set-Cookie", "Www-Authenticate", "Location",
	"X-Powered-By", "X-Frame-Options", "Content-Security-Policy",
	"Strict-Transport-Security",
}

// extractKeyHeaders picks the recon-relevant headers out of httpx's
// ResponseHeaders map (map[string]interface{}, values may be string or
// []string). Case-insensitive matching; Set-Cookie becomes "present".
func extractKeyHeaders(all map[string]interface{}) map[string]string {
	if len(all) == 0 {
		return nil
	}
	// httpx stores headers with canonical case (e.g. "Server"); normalize lookup.
	lower := make(map[string]string, len(all))
	for k, v := range all {
		s := headerValue(v)
		if s == "" {
			continue
		}
		lower[strings.ToLower(k)] = s
	}
	out := map[string]string{}
	for _, k := range keyHeaders {
		v := lower[strings.ToLower(k)]
		if v == "" {
			continue
		}
		if strings.EqualFold(k, "Set-Cookie") {
			// Presence flag only: the value is session material and must never
			// be persisted into the asset graph (P1 security).
			v = "present"
		}
		out[k] = v
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// headerValue flattens an httpx header value (string | []string | other).
func headerValue(v interface{}) string {
	switch t := v.(type) {
	case string:
		return t
	case []string:
		return strings.Join(t, "; ")
	case []interface{}:
		parts := make([]string, 0, len(t))
		for _, x := range t {
			if s, ok := x.(string); ok {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, "; ")
	default:
		return ""
	}
}

func tlsFromClients(resp *clients.Response) *capability.TLSResult {
	if resp == nil {
		return nil
	}
	out := &capability.TLSResult{
		Host:              resp.Host,
		IP:                resp.IP,
		Port:              resp.Port,
		CN:                resp.SubjectCN,
		SANs:              resp.SubjectAN,
		IssuerCN:          resp.IssuerCN,
		IssuerDN:          resp.IssuerDN,
		NotBefore:         resp.NotBefore,
		NotAfter:          resp.NotAfter,
		TLSVersion:        resp.Version,
		Cipher:            resp.Cipher,
		JarmHash:          resp.JarmHash,
		SelfSigned:        resp.SelfSigned,
		Expired:           resp.Expired,
		FingerprintSHA256: resp.FingerprintHash.SHA256,
	}
	for _, d := range resp.Domains {
		if d != "" && !contains(out.SANs, d) {
			out.SANs = append(out.SANs, d)
		}
	}
	return out
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
