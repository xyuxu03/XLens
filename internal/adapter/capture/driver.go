// Per-scan capture windows (ADR 0013): the traffic_capture capability drives
// engines (katana) through an ephemeral loopback MITM proxy and harvests the
// observed exchanges. Independent from the global background service (ADR
// 0012 §A): sessions are job-scoped (the collector callback belongs to one
// executor run), so there is no pooling — a semaphore bounds concurrent
// listeners and Close releases the slot at job end.

package capture

import (
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/projectdiscovery/martian/v3"

	"github.com/xyuxu/xlens/internal/capability"

	pxproxy "github.com/projectdiscovery/proxify"
	"github.com/projectdiscovery/proxify/pkg/certs"
	"github.com/projectdiscovery/proxify/pkg/logger/elastic"
	"github.com/projectdiscovery/proxify/pkg/logger/kafka"
	"github.com/projectdiscovery/proxify/pkg/types"
)

// DefaultMaxSessions bounds concurrent per-scan capture listeners: each is a
// proxify instance with its own MITM machinery; unbounded growth would let
// one large pipeline exhaust loopback ports/fds.
const DefaultMaxSessions = 8

// Driver implements capability.CaptureDriver for per-scan sessions.
type Driver struct {
	caDir string
	log   *slog.Logger
	sem   chan struct{}

	caOnce sync.Once
	caErr  error
}

// NewDriver builds the per-scan capture driver. caDir is shared with the
// global capture service (same CA trust anchor, ADR 0012); the CA
// materializes lazily on the first session.
func NewDriver(caDir string, maxSessions int, log *slog.Logger) *Driver {
	if maxSessions <= 0 {
		maxSessions = DefaultMaxSessions
	}
	if log == nil {
		log = slog.Default()
	}
	return &Driver{caDir: caDir, log: log, sem: make(chan struct{}, maxSessions)}
}

// Session opens one capture window chained to upstream (the exec layer
// passes the job's guard proxy URL so every MITM-forwarded hop stays
// scope/egress enforced, ADR 0011). collect fires from proxy goroutines for
// every MITM-observed request/response pair (http/https only; CONNECT
// plumbing and the proxy's own pages are filtered — the same rules as the
// global capture service).
func (d *Driver) Session(upstream string, collect func(capability.CapturedRequest)) (capability.CaptureSession, error) {
	d.caOnce.Do(func() {
		if err := ensureCADir(d.caDir); err != nil {
			d.caErr = err
			return
		}
		// certs.LoadCerts populates the package-global cert/key the MITM
		// config reads (generates on first boot, 0600); process-global and
		// idempotent — the global capture service loads the same dir.
		if err := certs.LoadCerts(d.caDir); err != nil {
			d.caErr = err
		}
	})
	if d.caErr != nil {
		return nil, fmt.Errorf("capture CA: %w", d.caErr)
	}
	d.sem <- struct{}{}
	releaseSem := func() { <-d.sem }

	addr, err := freeLoopbackAddr()
	if err != nil {
		releaseSem()
		return nil, err
	}
	s := &session{addr: addr, semRelease: releaseSem}
	p, err := pxproxy.NewProxy(&pxproxy.Options{
		ListenAddrHTTP: addr,
		Verbosity:      types.VerbositySilent,
		// Library mode (ADR 0012 §A): no dumps, no DSL — but the upstream
		// chain carries the job's guard proxy (per-hop enforcement, ADR
		// 0011) and the platform proxy behind it. Requests-number matches
		// the upstream CLI default (rotate every request; 0 has different
		// round-robin semantics).
		UpstreamHTTPProxies:         upstreamList(upstream),
		UpstreamProxyRequestsNumber: 1,
		Elastic:                     &elastic.Options{},
		Kafka:                       &kafka.Options{},
		OnResponseCallback: func(resp *http.Response, mctx *martian.Context) error {
			return harvest(resp, mctx, addr, collect)
		},
	})
	if err != nil {
		releaseSem()
		return nil, fmt.Errorf("create capture proxy: %w", err)
	}
	s.p = p
	runErr := make(chan error, 1)
	go func() { runErr <- p.Run() }()
	// "Started" means "serving": wait until the listener accepts so engines
	// connect immediately after Session returns. A bind failure (port stolen
	// in the pre-pick race) surfaces as a returned error — the forked proxy
	// never exits the host process on listen errors.
	deadline := time.Now().Add(3 * time.Second)
	for {
		conn, derr := net.DialTimeout("tcp", addr, 200*time.Millisecond)
		if derr == nil {
			_ = conn.Close()
			s.serving.Store(true)
			return s, nil
		}
		select {
		case err := <-runErr:
			releaseSem()
			return nil, fmt.Errorf("capture proxy run: %w", err)
		default:
		}
		if time.Now().After(deadline) {
			releaseSem()
			return nil, fmt.Errorf("capture proxy did not start listening: %w", derr)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

type session struct {
	addr       string
	p          *pxproxy.Proxy
	semRelease func()
	serving    atomic.Bool
}

// URL implements capability.CaptureSession: the loopback proxy engines point
// their Proxy option at.
func (s *session) URL() string { return "http://" + s.addr }

// Close implements capability.CaptureSession: releases the driver slot.
// proxify's upstream Stop is a no-op, so the listener itself serves until
// process end — bounded by the semaphore; the per-job lifecycle keeps the
// steady-state count near zero (documented ADR 0013).
func (s *session) Close() {
	s.serving.Store(false)
	if s.semRelease != nil {
		s.semRelease()
	}
}

// upstreamList renders the chain parameter for proxify's
// UpstreamHTTPProxies (empty = direct).
func upstreamList(upstream string) []string {
	if upstream == "" {
		return nil
	}
	return []string{upstream}
}

// freeLoopbackAddr picks an unused loopback port (bind/close/reuse). The
// steal window between close and proxify's bind is tiny on loopback; the
// forked proxy returns the bind error instead of exiting, so the worst case
// is one failed job, never a dead platform.
func freeLoopbackAddr() (string, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	addr := l.Addr().String()
	if err := l.Close(); err != nil {
		return "", err
	}
	return addr, nil
}
