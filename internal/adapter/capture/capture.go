// Package capture embeds the proxify MITM forward proxy (ADR 0012): live
// traffic through the platform is captured into the project's endpoint table
// as the highest-confidence endpoint source. Transport-only — all PD types
// stay inside this package; the ingester below speaks the platform's core
// store interfaces.
package capture

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/projectdiscovery/gologger"
	"github.com/projectdiscovery/gologger/levels"
	"github.com/projectdiscovery/martian/v3"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/merger"
	"github.com/xyuxu/xlens/internal/scanner/model"

	pxproxy "github.com/projectdiscovery/proxify"
	"github.com/projectdiscovery/proxify/pkg/certs"
	"github.com/projectdiscovery/proxify/pkg/logger/elastic"
	"github.com/projectdiscovery/proxify/pkg/logger/kafka"
	"github.com/projectdiscovery/proxify/pkg/types"
)

// coalesceWindow collapses repeated hits on the same (method, url) — a
// browsing session re-fetches the same endpoint constantly and the embedded
// SQLite must not see one write per request.
const coalesceWindow = 30 * time.Second

// Store is the persistence surface the ingester needs: the asset graph
// (url/webapp upserts) plus the canonical endpoint table.
type Store interface {
	asset.Store
	model.EndpointStore
}

// Config configures the capture service (already validated by config).
type Config struct {
	Listen    string
	CADir     string
	ProjectID string
	// Scope is the attribution project's scope; empty allows everything.
	Scope *merger.Scope
	// LogHosts are the proxy's own virtual hosts (proxify banner / CA page)
	// whose traffic must not be ingested.
	Now func() time.Time
}

// Service runs the embedded capture proxy and ingests observed traffic.
type Service struct {
	cfg   Config
	ing   *ingester
	log   *slog.Logger
	proxy *pxproxy.Proxy
}

var silenceOnce sync.Once

// New builds the service: loads or generates the MITM CA (first boot),
// constructs the proxify proxy and the ingester. Call Start to listen.
func New(cfg Config, store Store, log *slog.Logger) (*Service, error) {
	if log == nil {
		log = slog.Default()
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	silenceOnce.Do(func() {
		gologger.DefaultLogger.SetMaxLevel(levels.LevelError)
	})
	// CA load/generation must precede NewProxy: setupHTTPProxy reads the
	// in-memory cert/key via GetMitMConfig. LoadCerts generates on first
	// boot (Proxify CA, key 0600) and reuses across restarts.
	if err := ensureCADir(cfg.CADir); err != nil {
		return nil, err
	}
	if err := certs.LoadCerts(cfg.CADir); err != nil {
		return nil, err
	}
	// The proxy's own virtual host (banner/CA page) must be excluded from
	// ingestion; it is derived from the configured listen address and is
	// immutable from here on (callback goroutines read it).
	var selfHost string
	if host, port, err := net.SplitHostPort(cfg.Listen); err == nil {
		selfHost = host + ":" + port
	}
	s := &Service{
		cfg: cfg,
		ing: newIngester(cfg, store, log, selfHost),
		log: log,
	}
	p, err := pxproxy.NewProxy(&pxproxy.Options{
		ListenAddrHTTP: cfg.Listen,
		Verbosity:      types.VerbositySilent,
		// Library mode: no dump files, no DSL, no upstream chain — the
		// platform owns persistence; proxify owns transport + MITM only.
		// Elastic/Kafka must be non-nil: proxify's logger dereferences
		// them unconditionally (empty options = stores disabled).
		Elastic:            &elastic.Options{},
		Kafka:              &kafka.Options{},
		OnResponseCallback: s.onResponse,
	})
	if err != nil {
		return nil, err
	}
	s.proxy = p
	return s, nil
}

// Start begins listening. Proxify's Run() fatals (process exit) on a failed
// listener, so the bind is pre-checked here to surface config errors as a
// normal boot error; the residual race window between check and listen is
// accepted and noted in ADR 0012 §A.8.
func (s *Service) Start() error {
	l, err := net.Listen("tcp", s.cfg.Listen)
	if err != nil {
		return err
	}
	_ = l.Close()
	go func() {
		// Run blocks forever; errors are pre-checked above and proxify
		// handles per-connection errors internally.
		if err := s.proxy.Run(); err != nil {
			s.log.Error("capture proxy exited", "err", err)
		}
	}()
	// Run() binds asynchronously; wait until the listener actually accepts
	// so "started" means "serving" (callers — and tests — connect
	// immediately after Start).
	deadline := time.Now().Add(2 * time.Second)
	for {
		conn, derr := net.DialTimeout("tcp", s.cfg.Listen, 200*time.Millisecond)
		if derr == nil {
			_ = conn.Close()
			s.ing.running.Store(true)
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("capture proxy did not start listening: %w", derr)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// onResponse is the MITM response hook: it must return fast (the proxied
// client waits for it), so the record is handed to the ingest worker
// asynchronously; an overflowed queue drops the record (counted) rather than
// stalling traffic.
// ensureCADir materializes the CA directory (LoadCerts hard-exits via
// gologger.Fatal when its write fails, so the directory must exist first).
func ensureCADir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create capture CA dir: %w", err)
	}
	return nil
}

// harvest is the shared MITM response hook (ADR 0012 §A / §B): it filters
// the proxy's own pages, CONNECT plumbing and non-HTTP schemes, then hands
// the observed pair to collect. selfHost is the listener address (its own
// traffic must not loop back into the collector).
func harvest(resp *http.Response, _ *martian.Context, selfHost string, collect func(capability.CapturedRequest)) error {
	req := resp.Request
	if req == nil || req.URL == nil || req.Host == "" {
		return nil
	}
	if strings.EqualFold(req.Host, "proxify") || strings.EqualFold(req.Host, selfHost) {
		return nil
	}
	if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
		return nil
	}
	// CONNECT is the tunnel-establishment pseudo-request, not an endpoint;
	// the tunneled exchanges that follow are the real records.
	if req.Method == http.MethodConnect {
		return nil
	}
	collect(capability.CapturedRequest{
		Method:      req.Method,
		URL:         req.URL.String(),
		StatusCode:  resp.StatusCode,
		ContentType: resp.Header.Get("Content-Type"),
	})
	return nil
}

func (s *Service) onResponse(resp *http.Response, mctx *martian.Context) error {
	return harvest(resp, mctx, s.ing.selfHost, s.ing.offer)
}

// Status implements capability.CaptureRuntime (operator surface).
func (s *Service) Status() capability.CaptureStatus {
	return capability.CaptureStatus{
		Enabled:   true,
		Listen:    s.cfg.Listen,
		ProjectID: s.cfg.ProjectID,
		Running:   s.ing.running.Load(),
		CAReady:   true, // New succeeded ⇒ CA loaded/generated
		Captured:  s.ing.captured.Load(),
		Dropped:   s.ing.dropped.Load(),
	}
}

// CAPEM implements capability.CaptureRuntime: the MITM root certificate for
// browser trust-store installation (HTTPS decryption requires it).
func (s *Service) CAPEM() ([]byte, error) {
	buf, err := certs.GetRawCA()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Close stops the ingest worker.
func (s *Service) Close() {
	s.ing.Close()
}

// ---------------------------------------------------------------------------
// Ingester
// ---------------------------------------------------------------------------

type ingester struct {
	store     Store
	graph     *asset.Graph
	projectID string
	scope     *merger.Scope
	log       *slog.Logger
	now       func() time.Time

	// selfHost excludes the proxy's own listener traffic; set once in New
	// (immutable: the proxify callback goroutines read it lock-free).
	selfHost string

	queue   chan capability.CapturedRequest
	closing chan struct{}
	wg      sync.WaitGroup

	mu       sync.Mutex
	recent   map[string]time.Time
	captured atomic.Int64
	dropped  atomic.Int64
	running  atomic.Bool
}

func newIngester(cfg Config, store Store, log *slog.Logger, selfHost string) *ingester {
	g := &ingester{
		store:     store,
		graph:     asset.NewGraph(store, log),
		projectID: cfg.ProjectID,
		scope:     cfg.Scope,
		log:       log,
		now:       cfg.Now,
		selfHost:  selfHost,
		queue:     make(chan capability.CapturedRequest, 1024),
		closing:   make(chan struct{}),
		recent:    map[string]time.Time{},
	}
	g.wg.Add(1)
	go g.worker()
	return g
}

// offer enqueues one record; a full queue drops (traffic first).
func (g *ingester) offer(r capability.CapturedRequest) {
	select {
	case g.queue <- r:
	default:
		g.dropped.Add(1)
	}
}

func (g *ingester) worker() {
	defer g.wg.Done()
	for {
		select {
		case <-g.closing:
			return
		case r := <-g.queue:
			g.ingest(context.Background(), r)
		}
	}
}

// ingest maps one observed request/response pair onto the endpoint table +
// the asset graph. Endpoint confidence is authoritative (ADR 0012 §A.4):
// real traffic proves the endpoint live.
func (g *ingester) ingest(ctx context.Context, r capability.CapturedRequest) {
	url := strings.TrimSpace(r.URL)
	if url == "" || !strings.Contains(url, "://") {
		return
	}
	method := strings.ToUpper(strings.TrimSpace(r.Method))
	if method == "" {
		method = http.MethodGet
	}
	// Scope defines the project boundary: hits outside a non-empty scope
	// are discarded (debug-logged, counted) — the operator's incidental
	// browsing must not pollute the project's assets.
	if !g.scope.InScope(asset.TypeEndpoint, method+" "+url) {
		g.dropped.Add(1)
		g.log.Debug("capture dropped out of scope", "url", url)
		return
	}
	key := method + " " + url
	now := g.now()
	g.mu.Lock()
	if t, ok := g.recent[key]; ok && now.Sub(t) < coalesceWindow {
		g.mu.Unlock()
		return
	}
	g.recent[key] = now
	if len(g.recent) > 4096 {
		for k, ts := range g.recent {
			if now.Sub(ts) > coalesceWindow {
				delete(g.recent, k)
			}
		}
	}
	g.mu.Unlock()

	e := &model.Endpoint{
		ID:          uuid.NewString(),
		ProjectID:   g.projectID,
		Method:      method,
		URL:         url,
		ContentType: r.ContentType,
		StatusCode:  r.StatusCode,
		Source:      "traffic_capture",
		Confidence:  "authoritative",
		From:        "capture",
		FirstSeen:   now,
		LastSeen:    now,
	}
	if err := g.store.UpsertEndpoint(ctx, e); err != nil {
		g.log.Warn("capture endpoint upsert failed", "err", err)
		return
	}
	f := asset.Finding{
		Type:   asset.TypeURL,
		Value:  url,
		Attrs:  map[string]any{"method": method, "status_code": r.StatusCode},
		Source: "traffic_capture",
	}
	// URL findings belong to their canonical webapp origin (mirror of the
	// http_probe reducer's shape).
	if origin, err := asset.NormalizeOrigin(url); err == nil {
		if _, err := g.graph.Ingest(ctx, g.projectID, "", asset.Finding{
			Type: asset.TypeWebApp, Value: origin, Source: "traffic_capture",
		}); err != nil {
			g.log.Warn("capture webapp upsert failed", "err", err)
		}
		f.Relations = append(f.Relations, asset.FindingRelation{
			Relation: asset.RelBelongsTo,
			Target:   asset.Ref{Type: asset.TypeWebApp, Value: origin},
		})
	}
	if _, err := g.graph.Ingest(ctx, g.projectID, "", f); err != nil {
		g.log.Warn("capture url upsert failed", "err", err)
		return
	}
	g.captured.Add(1)
}

// Close stops the worker (drains nothing: pending records are dropped with
// process shutdown).
func (g *ingester) Close() {
	close(g.closing)
	g.wg.Wait()
}
