// Package httpfuzz is XLens' in-process directory/content fuzzer. It replaces
// the former external ffuf binary: no CLI, no PATH lookup, no fallback. The
// capability contract (WebFuzzer) and result model are unchanged.
package httpfuzz

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/netx"
)

const (
	maxBodyBytes       = 1 << 20
	defaultThreads     = 20
	defaultMaxRequests = 2000
	defaultTimeout     = 10 * time.Second
)

// Config holds platform defaults; per-query values override them.
type Config struct {
	Extensions string
	Threads    int
	Timeout    time.Duration
	// MaxRequests caps candidates per root (wildcard/WAF protection).
	MaxRequests int
}

type Adapter struct {
	cfg Config
	log *slog.Logger
}

func New(cfg Config, log *slog.Logger) *Adapter {
	if cfg.Threads <= 0 {
		cfg.Threads = defaultThreads
	}
	if cfg.MaxRequests <= 0 {
		cfg.MaxRequests = defaultMaxRequests
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = defaultTimeout
	}
	if log == nil {
		log = slog.Default()
	}
	return &Adapter{cfg: cfg, log: log}
}

// Configured is always true: the fuzzer is in-process and needs no external
// binary. The fuzz stage is optional in the discovery strategies; its wordlist
// rides the query (platform "web-dir" dictionary).
func (a *Adapter) Configured() bool { return true }

func (a *Adapter) Fuzz(ctx context.Context, q capability.FuzzQuery, emit func(capability.FuzzResult) error) error {
	// The dictionary rides the query ("web-dir" from the platform dictionary
	// service); the embedded seed wordlist is only the empty-query fallback.
	words := q.Words
	if len(words) == 0 {
		words = DefaultWordlist()
	}
	exts := splitList(q.Extensions)
	if len(exts) == 0 {
		exts = splitList(a.cfg.Extensions)
	}
	threads := q.Rate
	if threads <= 0 {
		threads = a.cfg.Threads
	}
	if threads <= 0 {
		threads = defaultThreads
	}
	maxRequests := a.cfg.MaxRequests
	if maxRequests <= 0 {
		maxRequests = defaultMaxRequests
	}
	timeout := q.Timeout
	if timeout <= 0 || timeout > a.cfg.Timeout {
		timeout = a.cfg.Timeout
	}
	client, err := newClient(q.Proxy, timeout)
	if err != nil {
		return err
	}
	for _, root := range q.Roots {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		rootCtx := ctx
		var cancel context.CancelFunc
		if q.MaxTime > 0 {
			rootCtx, cancel = context.WithTimeout(ctx, q.MaxTime)
		}
		err := a.fuzzRoot(rootCtx, client, root, words, exts, threads, maxRequests, q, emit)
		if cancel != nil {
			cancel()
		}
		if err != nil {
			a.log.Warn("fuzz root failed", "root", root, "err", err)
		}
	}
	return ctx.Err()
}

func (a *Adapter) fuzzRoot(ctx context.Context, client *http.Client, root string, words, exts []string, threads, maxRequests int, q capability.FuzzQuery, emit func(capability.FuzzResult) error) error {
	baseStatus, baseLen, hasBaseline := baseline(ctx, client, root, q.Headers)
	candidates := make([]string, 0, len(words)*(1+len(exts)))
	for _, w := range words {
		w = strings.TrimSpace(strings.TrimLeft(w, "/"))
		if w == "" {
			continue
		}
		candidates = append(candidates, w)
		for _, ext := range exts {
			candidates = append(candidates, w+ext)
		}
	}
	if len(candidates) > maxRequests {
		candidates = candidates[:maxRequests]
	}

	var (
		next     atomic.Int64
		wg       sync.WaitGroup
		mu       sync.Mutex
		firstErr error
		once     sync.Once
	)
	// cancelRoot stops every remaining worker as soon as one worker hits an
	// emit error (e.g. database write failure or lease fencing rejection).
	// Swallowing emit errors and returning ctx.Err() left the job marked
	// done with silently incomplete output (XL-P1 finding).
	fuzzCtx, cancelRoot := context.WithCancel(ctx)
	defer cancelRoot()
	workers := threads
	if workers > len(candidates) {
		workers = len(candidates)
	}
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				if fuzzCtx.Err() != nil {
					return
				}
				idx := int(next.Add(1)) - 1
				if idx >= len(candidates) {
					return
				}
				word := candidates[idx]
				res, ok := probe(fuzzCtx, client, root, word, q)
				if !ok {
					continue
				}
				// 404s are noise; an identical wildcard response is noise too.
				if res.StatusCode == http.StatusNotFound {
					continue
				}
				if hasBaseline && res.StatusCode == baseStatus && res.ContentLength == baseLen {
					continue
				}
				mu.Lock()
				err := emit(res)
				mu.Unlock()
				if err != nil {
					once.Do(func() {
						firstErr = err
						cancelRoot()
					})
					return
				}
			}
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return firstErr
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return fuzzCtx.Err()
}

// baseline sends two random paths. A stable response (same status+length) is
// the wildcard/catch-all signature; candidates matching it are dropped.
func baseline(ctx context.Context, client *http.Client, root string, headers map[string]string) (status int, length int64, ok bool) {
	first, ok1 := probe(ctx, client, root, "xlens-baseline-"+randomSuffix(), queryHeaders(headers))
	second, ok2 := probe(ctx, client, root, "xlens-baseline-"+randomSuffix(), queryHeaders(headers))
	if !ok1 || !ok2 {
		return 0, 0, false
	}
	if first.StatusCode != second.StatusCode || first.ContentLength != second.ContentLength {
		return 0, 0, false
	}
	return first.StatusCode, first.ContentLength, true
}

func queryHeaders(h map[string]string) capability.FuzzQuery {
	return capability.FuzzQuery{Headers: h, Method: http.MethodGet}
}

func probe(ctx context.Context, client *http.Client, root, word string, q capability.FuzzQuery) (capability.FuzzResult, bool) {
	target := strings.TrimRight(root, "/") + "/" + strings.TrimLeft(word, "/")
	req, err := http.NewRequestWithContext(ctx, method(q.Method), target, nil)
	if err != nil {
		return capability.FuzzResult{}, false
	}
	for k, v := range q.Headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return capability.FuzzResult{}, false
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return capability.FuzzResult{}, false
	}
	text := string(body)
	return capability.FuzzResult{
		URL:              target,
		StatusCode:       resp.StatusCode,
		ContentLength:    int64(len(body)),
		ContentWords:     int64(len(strings.Fields(text))),
		ContentLines:     int64(strings.Count(text, "\n") + 1),
		ContentType:      resp.Header.Get("Content-Type"),
		RedirectLocation: resp.Header.Get("Location"),
	}, true
}

func method(m string) string {
	if strings.TrimSpace(m) == "" {
		return http.MethodGet
	}
	return strings.ToUpper(strings.TrimSpace(m))
}

func newClient(proxyURL string, timeout time.Duration) (*http.Client, error) {
	tr, err := netx.Transport(proxyURL)
	if err != nil {
		return nil, fmt.Errorf("fuzz proxy: %w", err)
	}
	// Scanner targets frequently use self-signed certificates; fuzz results
	// are endpoint candidates, not trust decisions.
	tr.TLSClientConfig = insecureTLSConfig()
	return &http.Client{
		Transport: tr,
		Timeout:   timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}, nil
}

func splitList(s string) []string {
	var out []string
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '\n' || r == ' ' || r == '\t' }) {
		if f = strings.TrimSpace(f); f != "" {
			if !strings.HasPrefix(f, ".") {
				f = "." + f
			}
			out = append(out, f)
		}
	}
	return out
}

func randomSuffix() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

func insecureTLSConfig() *tls.Config {
	return &tls.Config{InsecureSkipVerify: true} //nolint:gosec // scanning targets may use self-signed certs
}
