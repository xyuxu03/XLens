// Package realtime implements the in-process SSE subscription hub and shared
// reconciler for the console. It is intentionally transport-free: HTTP
// handlers own connections and writing, while this package owns bounded
// per-connection queues, bounded replay rings, capacity limits and the
// low-frequency reconciliation of committed PostgreSQL state.
package realtime

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service/contract"
)

var (
	// ErrCapacity is returned when a per-principal or global connection cap
	// would be exceeded.
	ErrCapacity = errors.New("stream capacity exceeded")
	// ErrShuttingDown is returned once Hub.Shutdown has started.
	ErrShuttingDown = errors.New("realtime hub is shutting down")
	// ErrStoreUnavailable is returned when the narrow read store is missing.
	ErrStoreUnavailable = errors.New("realtime read store unavailable")
)

// ScopeKind identifies the two subscription families plus the global scope.
type ScopeKind string

const (
	ScopeKindScan    ScopeKind = "scan"
	ScopeKindProject ScopeKind = "project"
	ScopeKindGlobal  ScopeKind = "global"
)

// Scope is a comparable subscription scope key.
type Scope struct {
	Kind ScopeKind
	ID   string
}

func ScanScope(scanID string) Scope       { return Scope{Kind: ScopeKindScan, ID: scanID} }
func ProjectScope(projectID string) Scope { return Scope{Kind: ScopeKindProject, ID: projectID} }
func GlobalScope() Scope                  { return Scope{Kind: ScopeKindGlobal} }

// Store is the narrow read surface the reconciler and request handlers need.
// *storage.Store satisfies it; tests use an in-memory fake.
type Store interface {
	GetScan(ctx context.Context, id string) (*model.Scan, error)
	GetScanBySeq(ctx context.Context, seq int) (*model.Scan, error)
	ListStages(ctx context.Context, scanID string) ([]*model.Stage, error)
	ListScans(ctx context.Context, q model.ScanQuery) ([]*model.Scan, error)
	CountScans(ctx context.Context, q model.ScanQuery) (int, error)
	LatestScanEventSeq(ctx context.Context, scanID string) (int64, error)
	GetProject(ctx context.Context, id string) (*asset.Project, error)
	GetProjectBySeq(ctx context.Context, seq int) (*asset.Project, error)
	ListProjects(ctx context.Context) ([]*asset.Project, error)
}

// Config tunes the hub. Zero values fall back to defaults (with env overrides).
type Config struct {
	Store               Store
	Log                 *slog.Logger
	RootContext         context.Context
	Instance            string
	ScanInterval        time.Duration
	PausedInterval      time.Duration
	ScopeInterval       time.Duration
	Heartbeat           time.Duration
	WriteTimeout        time.Duration
	ReplayTTL           time.Duration
	ReplayLimit         int
	ReplayMaxBytes      int
	MaxReplayTotalBytes int
	MaxPerPrincipal     int
	MaxGlobal           int
	MaxFrames           int
	MaxBytes            int
	Now                 func() time.Time
}

// DefaultConfig returns process defaults, allowing operators to tune cadence
// without a config schema change.
func DefaultConfig() Config {
	return Config{
		ScanInterval:        envDuration("XLENS_REALTIME_SCAN_INTERVAL", 2*time.Second),
		PausedInterval:      envDuration("XLENS_REALTIME_PAUSED_INTERVAL", 30*time.Second),
		ScopeInterval:       envDuration("XLENS_REALTIME_SCOPE_INTERVAL", 4*time.Second),
		Heartbeat:           envDuration("XLENS_REALTIME_HEARTBEAT", 15*time.Second),
		WriteTimeout:        envDuration("XLENS_REALTIME_WRITE_TIMEOUT", 15*time.Second),
		ReplayTTL:           envDuration("XLENS_REALTIME_REPLAY_TTL", 2*time.Minute),
		ReplayLimit:         envInt("XLENS_REALTIME_REPLAY_LIMIT", 512),
		ReplayMaxBytes:      envInt("XLENS_REALTIME_REPLAY_MAX_BYTES", 1<<20),
		MaxReplayTotalBytes: envInt("XLENS_REALTIME_REPLAY_TOTAL_BYTES", 16<<20),
		MaxPerPrincipal:     envInt("XLENS_REALTIME_MAX_PER_PRINCIPAL", 8),
		MaxGlobal:           envInt("XLENS_REALTIME_MAX_GLOBAL", 256),
		MaxFrames:           64,
		MaxBytes:            256 * 1024,
	}
}

func (c Config) withDefaults() Config {
	def := DefaultConfig()
	if c.RootContext == nil {
		c.RootContext = context.Background()
	}
	if c.Log == nil {
		c.Log = slog.Default()
	}
	if c.ScanInterval <= 0 {
		c.ScanInterval = def.ScanInterval
	}
	if c.PausedInterval <= 0 {
		c.PausedInterval = def.PausedInterval
	}
	if c.ScopeInterval <= 0 {
		c.ScopeInterval = def.ScopeInterval
	}
	if c.Heartbeat <= 0 {
		c.Heartbeat = def.Heartbeat
	}
	if c.WriteTimeout <= 0 {
		c.WriteTimeout = def.WriteTimeout
	}
	if c.ReplayTTL <= 0 {
		c.ReplayTTL = def.ReplayTTL
	}
	if c.ReplayLimit <= 0 {
		c.ReplayLimit = def.ReplayLimit
	}
	if c.ReplayMaxBytes <= 0 {
		c.ReplayMaxBytes = def.ReplayMaxBytes
	}
	if c.MaxReplayTotalBytes <= 0 {
		c.MaxReplayTotalBytes = def.MaxReplayTotalBytes
	}
	if c.MaxPerPrincipal <= 0 {
		c.MaxPerPrincipal = def.MaxPerPrincipal
	}
	if c.MaxGlobal <= 0 {
		c.MaxGlobal = def.MaxGlobal
	}
	if c.MaxFrames <= 0 {
		c.MaxFrames = def.MaxFrames
	}
	if c.MaxBytes <= 0 {
		c.MaxBytes = def.MaxBytes
	}
	if c.Instance == "" {
		c.Instance = randomInstance()
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	return c
}

// Hub is the single process-wide subscription manager.
type Hub struct {
	cfg Config
	log *slog.Logger

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu         sync.Mutex
	started    bool
	shutting   bool
	instance   string
	counter    uint64
	totalSubs  int
	scanSubs   map[string]map[*Subscription]struct{}
	scopeSubs  map[Scope]map[*Subscription]struct{}
	byPrinc    map[string]map[*Subscription]struct{}
	scanWatch  map[string]*scanWatch
	scopeWatch map[Scope]*scopeWatch
	rings      map[Scope]*replayRing
	ringBytes  int
	wake       chan struct{}

	shutdownDone chan struct{}
	shutdownErr  error
}

// New builds a hub. The reconciler goroutine is started lazily on the first
// subscription, so an idle process has no realtime timers or database reads.
func New(cfg Config) *Hub {
	cfg = cfg.withDefaults()
	ctx, cancel := context.WithCancel(cfg.RootContext)
	return &Hub{
		cfg: cfg, log: cfg.Log, ctx: ctx, cancel: cancel,
		instance:   cfg.Instance,
		scanSubs:   make(map[string]map[*Subscription]struct{}),
		scopeSubs:  make(map[Scope]map[*Subscription]struct{}),
		byPrinc:    make(map[string]map[*Subscription]struct{}),
		scanWatch:  make(map[string]*scanWatch),
		scopeWatch: make(map[Scope]*scopeWatch),
		rings:      make(map[Scope]*replayRing),
		wake:       make(chan struct{}, 1),
	}
}

func randomInstance() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return hex.EncodeToString(b[:])
}

func envDuration(name string, def time.Duration) time.Duration {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return def
	}
	if d, err := time.ParseDuration(raw); err == nil && d > 0 {
		return d
	}
	if n, err := strconv.Atoi(raw); err == nil && n > 0 {
		return time.Duration(n) * time.Millisecond
	}
	return def
}

func envInt(name string, def int) int {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return def
	}
	return n
}

func (h *Hub) now() time.Time { return h.cfg.Now() }

// Instance returns the process instance tag used in notification IDs.
func (h *Hub) Instance() string { return h.instance }

// Heartbeat returns the configured heartbeat cadence.
func (h *Hub) Heartbeat() time.Duration { return h.cfg.Heartbeat }

// WriteTimeout returns the per-frame network write deadline budget.
func (h *Hub) WriteTimeout() time.Duration { return h.cfg.WriteTimeout }

// ActiveSubscriptions reports the number of registered subscriptions.
func (h *Hub) ActiveSubscriptions() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.totalSubs
}

// ReadyPayload builds the ready frame data for a scope.
func (h *Hub) ReadyPayload(scope Scope) json.RawMessage {
	type readyData struct {
		V              int    `json:"v"`
		StreamVersion  int    `json:"stream_version"`
		Instance       string `json:"instance"`
		Resumable      bool   `json:"resumable"`
		ReplayWindowMS int64  `json:"replay_window_ms"`
		ReplayLimit    int    `json:"replay_limit"`
		HeartbeatMS    int64  `json:"heartbeat_ms"`
		Scope          string `json:"scope"`
		ScanID         string `json:"scan_id,omitempty"`
		ProjectID      string `json:"project_id,omitempty"`
	}
	out := readyData{
		V: StreamVersion, StreamVersion: StreamVersion, Instance: h.instance,
		Resumable: true, ReplayWindowMS: h.cfg.ReplayTTL.Milliseconds(),
		ReplayLimit: h.cfg.ReplayLimit, HeartbeatMS: h.cfg.Heartbeat.Milliseconds(),
		Scope: string(scope.Kind),
	}
	switch scope.Kind {
	case ScopeKindScan:
		out.ScanID = scope.ID
	case ScopeKindProject:
		out.ProjectID = scope.ID
	}
	return encodeJSON(out)
}

// Encode helpers re-exported for HTTP handlers to keep payloads identical.
func EncodeResetPayload(reason string) []byte    { return encodeReset(reason) }
func EncodeRemovedPayload(scanID string) []byte  { return encodeRemoved(scanID) }
func EncodeDrainingPayload(reason string) []byte { return encodeDraining(reason) }
func EncodeAccessRevokedPayload(s Scope) []byte  { return encodeAccessRevoked(s) }
func EncodeTerminalPayload(scanID string, status model.ScanStatus, latestSeq int64) []byte {
	return encodeTerminal(scanID, status, latestSeq)
}
func EncodeScopeSnapshot(scope Scope) []byte {
	return encodeScopeChanged(scope, []string{"snapshot"}, nil, nil)
}

// ScanBaseline is the committed state the handler read before subscribing.
// Seeding it lets the next reconcile detect changes that landed in the gap
// between the initial read and the subscription registration.
type ScanBaseline struct {
	Scan           *model.Scan
	Stages         []*model.Stage
	LatestEventSeq int64
	SeqKnown       bool
}

// ScopeBaseline is a committed snapshot of a scope's compact scan/project set.
type ScopeBaseline struct {
	obs scopeObservation
}

type SubscribeOptions struct {
	Principal   string
	LastEventID string
	Viewer      bool
}

type ScanSubscribeOptions struct {
	SubscribeOptions
	ScanID   string
	Baseline *ScanBaseline
}

type ScopeSubscribeOptions struct {
	SubscribeOptions
	Scope    Scope
	Baseline *ScopeBaseline
}

func normalizePrincipal(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return "__local__"
	}
	return p
}

func (h *Hub) ensureStartedLocked() {
	if h.started || h.shutting {
		return
	}
	h.started = true
	h.wg.Add(1)
	go h.run(h.ctx)
}

func (h *Hub) wakeLocked() {
	select {
	case h.wake <- struct{}{}:
	default:
	}
}

// SubscribeScan registers a single-scan subscription and returns the resume
// plan (replay frames for a valid cursor, or a reset reason).
func (h *Hub) SubscribeScan(opts ScanSubscribeOptions) (*Subscription, Resume, error) {
	if h.cfg.Store == nil {
		return nil, Resume{}, ErrStoreUnavailable
	}
	scanID := strings.TrimSpace(opts.ScanID)
	if scanID == "" {
		return nil, Resume{}, errors.New("scan id is required")
	}
	principal := normalizePrincipal(opts.Principal)

	h.mu.Lock()
	defer h.mu.Unlock()
	if h.shutting {
		return nil, Resume{}, ErrShuttingDown
	}
	if h.totalSubs >= h.cfg.MaxGlobal {
		return nil, Resume{}, ErrCapacity
	}
	if len(h.byPrinc[principal]) >= h.cfg.MaxPerPrincipal {
		return nil, Resume{}, ErrCapacity
	}
	scope := ScanScope(scanID)
	resume := h.resumeLocked(scope, opts.LastEventID)
	sub := newSubscription(h, scope, principal, opts.Viewer)
	if h.scanSubs[scanID] == nil {
		h.scanSubs[scanID] = make(map[*Subscription]struct{})
	}
	h.scanSubs[scanID][sub] = struct{}{}
	h.addPrincipalLocked(principal, sub)
	h.totalSubs++

	if h.scanWatch[scanID] == nil {
		w := &scanWatch{id: scanID}
		if opts.Baseline != nil && opts.Baseline.Scan != nil {
			w.last = observationFromBaseline(opts.Baseline)
			w.seqKnown = opts.Baseline.SeqKnown
			w.initialized = true
			w.terminal = w.last.status.Terminal()
		}
		if !w.terminal && !w.done {
			w.nextDue = h.now().Add(h.scanIntervalFor(w.last.status))
		}
		h.scanWatch[scanID] = w
	}
	h.ensureStartedLocked()
	h.wakeLocked()
	return sub, resume, nil
}

// SubscribeScope registers a project or global scope subscription.
func (h *Hub) SubscribeScope(opts ScopeSubscribeOptions) (*Subscription, Resume, error) {
	if h.cfg.Store == nil {
		return nil, Resume{}, ErrStoreUnavailable
	}
	scope := opts.Scope
	if scope.Kind != ScopeKindProject && scope.Kind != ScopeKindGlobal {
		return nil, Resume{}, errors.New("invalid scope")
	}
	if scope.Kind == ScopeKindProject && strings.TrimSpace(scope.ID) == "" {
		return nil, Resume{}, errors.New("project id is required")
	}
	principal := normalizePrincipal(opts.Principal)

	h.mu.Lock()
	defer h.mu.Unlock()
	if h.shutting {
		return nil, Resume{}, ErrShuttingDown
	}
	if h.totalSubs >= h.cfg.MaxGlobal {
		return nil, Resume{}, ErrCapacity
	}
	if len(h.byPrinc[principal]) >= h.cfg.MaxPerPrincipal {
		return nil, Resume{}, ErrCapacity
	}
	resume := h.resumeLocked(scope, opts.LastEventID)
	sub := newSubscription(h, scope, principal, opts.Viewer)
	if h.scopeSubs[scope] == nil {
		h.scopeSubs[scope] = make(map[*Subscription]struct{})
	}
	h.scopeSubs[scope][sub] = struct{}{}
	h.addPrincipalLocked(principal, sub)
	h.totalSubs++

	if h.scopeWatch[scope] == nil {
		w := &scopeWatch{scope: scope}
		if opts.Baseline != nil {
			w.last = opts.Baseline.obs
			w.initialized = true
		}
		if !w.done {
			w.nextDue = h.now().Add(h.cfg.ScopeInterval)
		}
		h.scopeWatch[scope] = w
	}
	h.ensureStartedLocked()
	h.wakeLocked()
	return sub, resume, nil
}

func (h *Hub) addPrincipalLocked(principal string, sub *Subscription) {
	if h.byPrinc[principal] == nil {
		h.byPrinc[principal] = make(map[*Subscription]struct{})
	}
	h.byPrinc[principal][sub] = struct{}{}
}

func (h *Hub) unsubscribe(sub *Subscription) {
	if sub == nil {
		return
	}
	h.mu.Lock()
	removed := h.detachLocked(sub)
	if removed {
		h.wakeLocked()
	}
	h.mu.Unlock()
}

// detachLocked removes a subscription from all maps. Caller holds h.mu.
func (h *Hub) detachLocked(sub *Subscription) bool {
	if sub == nil {
		return false
	}
	removed := false
	switch sub.scope.Kind {
	case ScopeKindScan:
		if subs := h.scanSubs[sub.scope.ID]; subs != nil {
			if _, ok := subs[sub]; ok {
				delete(subs, sub)
				removed = true
			}
			if len(subs) == 0 {
				delete(h.scanSubs, sub.scope.ID)
				delete(h.scanWatch, sub.scope.ID)
			}
		}
	default:
		if subs := h.scopeSubs[sub.scope]; subs != nil {
			if _, ok := subs[sub]; ok {
				delete(subs, sub)
				removed = true
			}
			if len(subs) == 0 {
				delete(h.scopeSubs, sub.scope)
				delete(h.scopeWatch, sub.scope)
			}
		}
	}
	if ps := h.byPrinc[sub.principal]; ps != nil {
		if _, ok := ps[sub]; ok {
			delete(ps, sub)
			removed = true
		}
		if len(ps) == 0 {
			delete(h.byPrinc, sub.principal)
		}
	}
	if removed && h.totalSubs > 0 {
		h.totalSubs--
	}
	return removed
}

// publish allocates a notification ID, appends to the scope replay ring and
// broadcasts to current subscribers. Caller holds h.mu.
func (h *Hub) publishLocked(scope Scope, event string, data []byte) Frame {
	h.counter++
	f := Frame{ID: formatFrameID(h.instance, h.counter), Event: event, Data: data}
	h.appendRingLocked(scope, f)
	h.broadcastLocked(scope, f)
	return f
}

func (h *Hub) broadcastLocked(scope Scope, f Frame) {
	priority := isPriorityEvent(f.Event)
	var subs map[*Subscription]struct{}
	switch scope.Kind {
	case ScopeKindScan:
		subs = h.scanSubs[scope.ID]
	default:
		subs = h.scopeSubs[scope]
	}
	for sub := range subs {
		sub.enqueue(f, priority)
	}
}

// RecordFrame allocates a notification ID, stores the frame in the scope's
// replay ring, and returns it without broadcasting (used for per-connection
// authoritative snapshots so their cursor is resumable).
func (h *Hub) RecordFrame(scope Scope, event string, data []byte) Frame {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.counter++
	f := Frame{ID: formatFrameID(h.instance, h.counter), Event: event, Data: data}
	h.appendRingLocked(scope, f)
	return f
}

// NotifyScanChanged wakes the shared reconciler for a scan as soon as
// possible. Only committed state read by the reconciler is ever published.
func (h *Hub) NotifyScanChanged(scanID string) {
	scanID = strings.TrimSpace(scanID)
	if scanID == "" {
		return
	}
	h.mu.Lock()
	if w := h.scanWatch[scanID]; w != nil && !w.done && !w.terminal {
		w.nextDue = h.now()
		h.wakeLocked()
	}
	h.mu.Unlock()
}

// NotifyScopeChanged wakes project/global scope reconciliation. Empty
// projectID wakes every scope watch.
func (h *Hub) NotifyScopeChanged(projectID string) {
	projectID = strings.TrimSpace(projectID)
	h.mu.Lock()
	changed := false
	for scope, w := range h.scopeWatch {
		if w.done {
			continue
		}
		if projectID == "" || scope.Kind == ScopeKindGlobal || (scope.Kind == ScopeKindProject && scope.ID == projectID) {
			w.nextDue = h.now()
			changed = true
		}
	}
	if changed {
		h.wakeLocked()
	}
	h.mu.Unlock()
}

// Revoke disconnects every subscription for a principal, delivering an
// access_revoked control frame first. It returns the number detached.
func (h *Hub) Revoke(principal string) int {
	principal = normalizePrincipal(principal)
	h.mu.Lock()
	defer h.mu.Unlock()
	subs := make([]*Subscription, 0, len(h.byPrinc[principal]))
	for sub := range h.byPrinc[principal] {
		subs = append(subs, sub)
	}
	for _, sub := range subs {
		frame := Frame{Event: "access_revoked", Data: encodeAccessRevoked(sub.scope)}
		h.detachLocked(sub)
		sub.terminateWith(&frame)
	}
	if len(subs) > 0 {
		h.wakeLocked()
	}
	return len(subs)
}

// RevokeScope disconnects every subscriber of a scope (for example after a
// project permission change or deletion).
func (h *Hub) RevokeScope(scope Scope) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	var src map[*Subscription]struct{}
	if scope.Kind == ScopeKindScan {
		src = h.scanSubs[scope.ID]
	} else {
		src = h.scopeSubs[scope]
	}
	subs := make([]*Subscription, 0, len(src))
	for sub := range src {
		subs = append(subs, sub)
	}
	for _, sub := range subs {
		frame := Frame{Event: "access_revoked", Data: encodeAccessRevoked(scope)}
		h.detachLocked(sub)
		sub.terminateWith(&frame)
	}
	if len(subs) > 0 {
		h.wakeLocked()
	}
	return len(subs)
}

// Shutdown stops accepting subscriptions, sends draining to every connection,
// closes them, clears all maps and waits for the reconciler goroutine. It is
// idempotent and bounded by ctx.
func (h *Hub) Shutdown(ctx context.Context) error {
	if h == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	h.mu.Lock()
	if h.shutting {
		done := h.shutdownDone
		h.mu.Unlock()
		if done == nil {
			return nil
		}
		select {
		case <-done:
			h.mu.Lock()
			err := h.shutdownErr
			h.mu.Unlock()
			return err
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	h.shutting = true
	h.shutdownDone = make(chan struct{})
	h.cancel()

	// Collect unique subscriptions.
	subs := make(map[*Subscription]struct{})
	for _, m := range h.scanSubs {
		for sub := range m {
			subs[sub] = struct{}{}
		}
	}
	for _, m := range h.scopeSubs {
		for sub := range m {
			subs[sub] = struct{}{}
		}
	}
	for sub := range subs {
		frame := Frame{Event: "draining", Data: encodeDraining("server_shutdown")}
		sub.terminateWith(&frame)
	}
	// Clear all hub state immediately; handlers may still hold their
	// Subscription and drain the draining frame independently.
	h.scanSubs = make(map[string]map[*Subscription]struct{})
	h.scopeSubs = make(map[Scope]map[*Subscription]struct{})
	h.byPrinc = make(map[string]map[*Subscription]struct{})
	h.scanWatch = make(map[string]*scanWatch)
	h.scopeWatch = make(map[Scope]*scopeWatch)
	h.rings = make(map[Scope]*replayRing)
	h.ringBytes = 0
	h.totalSubs = 0
	done := h.shutdownDone
	h.mu.Unlock()

	wait := make(chan struct{})
	go func() {
		h.wg.Wait()
		close(wait)
	}()
	var err error
	select {
	case <-wait:
	case <-ctx.Done():
		err = ctx.Err()
	}
	h.mu.Lock()
	h.shutdownErr = err
	close(done)
	h.mu.Unlock()
	return err
}

// ResolveScan resolves a public scan ref (seq or full id), verifies that the
// owning project still exists, and returns the scan plus its stages.
func (h *Hub) ResolveScan(ctx context.Context, ref string) (*model.Scan, []*model.Stage, error) {
	if h == nil || h.cfg.Store == nil {
		return nil, nil, ErrStoreUnavailable
	}
	sc, err := h.scanByRef(ctx, ref)
	if err != nil {
		return nil, nil, err
	}
	if sc == nil {
		return nil, nil, model.ErrNotFound
	}
	if _, err := h.cfg.Store.GetProject(ctx, sc.ProjectID); err != nil {
		if errors.Is(err, model.ErrNotFound) {
			// A dangling scan whose project is gone is not visible.
			return nil, nil, model.ErrNotFound
		}
		return nil, nil, err
	}
	stages, err := h.cfg.Store.ListStages(ctx, sc.ID)
	if err != nil {
		return nil, nil, err
	}
	return sc, stages, nil
}

func (h *Hub) scanByRef(ctx context.Context, ref string) (*model.Scan, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, model.ErrNotFound
	}
	if seq, ok := contract.RefSeq(ref); ok {
		return h.cfg.Store.GetScanBySeq(ctx, seq)
	}
	return h.cfg.Store.GetScan(ctx, ref)
}

// ResolveProject resolves a public project ref (seq or full id).
func (h *Hub) ResolveProject(ctx context.Context, ref string) (*asset.Project, error) {
	if h == nil || h.cfg.Store == nil {
		return nil, ErrStoreUnavailable
	}
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, model.ErrNotFound
	}
	if seq, ok := contract.RefSeq(ref); ok {
		return h.cfg.Store.GetProjectBySeq(ctx, seq)
	}
	return h.cfg.Store.GetProject(ctx, ref)
}

// LatestEventSeq reads the current max committed event seq for a scan.
func (h *Hub) LatestEventSeq(ctx context.Context, scanID string) (int64, error) {
	if h == nil || h.cfg.Store == nil {
		return 0, ErrStoreUnavailable
	}
	return h.cfg.Store.LatestScanEventSeq(ctx, scanID)
}

// ReadScopeBaseline performs the pre-subscription scope read so the next
// reconcile can distinguish committed changes from the initial snapshot.
func (h *Hub) ReadScopeBaseline(ctx context.Context, scope Scope) (*ScopeBaseline, error) {
	if h == nil || h.cfg.Store == nil {
		return nil, ErrStoreUnavailable
	}
	obs, err := h.readScopeObservation(ctx, scope)
	if err != nil {
		return nil, err
	}
	if scope.Kind == ScopeKindProject && !obs.projectExists {
		return nil, model.ErrNotFound
	}
	return &ScopeBaseline{obs: obs}, nil
}
