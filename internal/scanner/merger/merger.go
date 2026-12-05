// Package merger is the single ingestion path for all findings (including
// relation targets): normalize → scope/egress enforce → upsert asset + edges →
// append observation (ADR 0005 §10.2). The scheduler wakes on these events.
package merger

import (
	"context"
	"fmt"
	"log/slog"
	"net/netip"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

// Scope enforcement modes (mirror policy constants).
const (
	Strict = "strict"
	Detect = "detect"
)

// Store is the persistence surface the merger needs.
type Store interface {
	asset.Store
	model.EndpointStore
	RecordObservation(ctx context.Context, o *model.Observation) error
}

// Config configures a per-scan Merger.
type Config struct {
	ProjectID   string
	ScanID      string
	StageID     string
	Capability  string
	Scope       *Scope
	Enforcement string
	Egress      *EgressPolicy
}

// Merger evaluates findings and persists assets + observations.
type Merger struct {
	store Store
	graph *asset.Graph
	cfg   Config
	now   func() time.Time
	log   *slog.Logger
}

// New builds a Merger. nil scope allows everything; nil egress uses the safe
// default.
func New(store Store, cfg Config, log *slog.Logger) *Merger {
	if log == nil {
		log = slog.Default()
	}
	if cfg.Egress == nil {
		cfg.Egress = DefaultEgress()
	}
	if cfg.Enforcement == "" {
		cfg.Enforcement = Strict
	}
	m := &Merger{store: store, graph: asset.NewGraph(store, log), cfg: cfg, now: time.Now, log: log}
	m.graph.WithRelationFilter(m.relationAllowed)
	return m
}

func (m *Merger) relationAllowed(rel asset.FindingRelation) (bool, error) {
	f := rel.Target
	inScope := m.cfg.Scope.InScope(f.Type, f.Value)
	explicitlyScoped := !m.cfg.Scope.Empty() && inScope
	if ip, ok := findingIP(asset.Finding{Type: f.Type, Value: f.Value}); ok && !m.cfg.Egress.Allowed(ip) && !explicitlyScoped {
		m.log.Warn("relation target dropped by egress policy", "type", f.Type, "value", f.Value, "ip", ip)
		return false, nil
	}
	if !inScope && m.cfg.Enforcement == Strict {
		m.log.Debug("relation target dropped out of scope", "type", f.Type, "value", f.Value)
		return false, nil
	}
	return true, nil
}

// WithClock injects a clock (tests).
func (m *Merger) WithClock(now func() time.Time) *Merger { m.now = now; return m }

// accept enforces the scope/egress policy for one finding (the shared gate
// of the single-finding path and the batch path). It returns false when the
// finding must be dropped. In detect mode it tags the local copy out_of_scope.
// Callers pass their own finding copy: the tag append only ever affects that
// copy.
func (m *Merger) accept(f *asset.Finding) bool {
	inScope := m.cfg.Scope.InScope(f.Type, f.Value)
	// "Explicitly scoped": a non-empty scope that actually contains this
	// subject. An empty scope is unrestricted, so it must NOT be treated as
	// intent — otherwise it would bypass the egress safety net entirely.
	explicitlyScoped := !m.cfg.Scope.Empty() && inScope
	if ip, ok := findingIP(*f); ok && !m.cfg.Egress.Allowed(ip) && !explicitlyScoped {
		// Explicit operator intent wins over the safety net: a target the
		// project scope declares is scanned on purpose, even when it resolves
		// to a private address (the primary XLens use case). Out-of-scope
		// private/metadata addresses stay blocked.
		m.log.Warn("finding dropped by egress policy (set egress.deny_private=false or widen scope to allow it)",
			"type", f.Type, "value", f.Value, "ip", ip)
		return false
	}
	if !inScope {
		if m.cfg.Enforcement == Strict {
			m.log.Debug("finding dropped out of scope", "type", f.Type, "value", f.Value)
			return false
		}
		f.Tags = append(f.Tags, "out_of_scope")
	}
	return true
}

// Process ingests one finding. It returns false when the finding was dropped by
// egress or strict scope enforcement. Endpoint findings additionally upsert
// the canonical endpoint table (M6, architecture §9). An egress drop is
// Warn-logged (not silent): "0 assets with no error" is the symptom operators
// report, and the cause must be visible in the scan log.
func (m *Merger) Process(ctx context.Context, f asset.Finding) (bool, error) {
	if !m.accept(&f) {
		return false, nil
	}
	// Content evidence FIRST: a finding that promises a body must never be
	// reported as ingested without its blob. Failure here fails the finding
	// (and therefore the job) — no asset-written-but-evidence-missing state.
	// The body itself never enters attrs/observation JSON: assets reference
	// the shared blob by the body_hash attr only.
	if f.Content != nil {
		if len(f.Content.Body) == 0 {
			return false, fmt.Errorf("finding %s@%s: empty content evidence", f.Type, f.Value)
		}
		cs, ok := m.store.(asset.ContentStore)
		if !ok {
			return false, fmt.Errorf("finding %s@%s: store has no content support, refusing to drop evidence", f.Type, f.Value)
		}
		if f.Content.Hash == "" {
			f.Content.Hash = asset.ContentHash(f.Content.Body)
		}
		if err := cs.PutContentBlob(ctx, f.Content.Hash, f.Content.ContentType, f.Content.Body); err != nil {
			return false, fmt.Errorf("persist content evidence for %s@%s: %w", f.Type, f.Value, err)
		}
		if f.Attrs == nil {
			f.Attrs = map[string]any{}
		}
		f.Attrs["body_hash"] = f.Content.Hash
		f.Content.Body = nil // keep the in-memory copy bounded after persist
	}
	a, err := m.graph.Ingest(ctx, m.cfg.ProjectID, m.cfg.ScanID, f)
	if err != nil {
		return false, err
	}
	if f.Type == asset.TypeEndpoint {
		if err := m.upsertEndpoint(ctx, f); err != nil {
			return false, err
		}
	}
	// A JS document's observation state is its content-addressed logical
	// version: repeated (URL, body_hash) writes converge on one observation,
	// while a changed body creates a second state and keeps the old history.
	obs := &model.Observation{
		ID:           uuid.NewString(),
		ScanID:       m.cfg.ScanID,
		StageID:      m.cfg.StageID,
		Capability:   m.cfg.Capability,
		SubjectType:  a.Type,
		SubjectValue: a.Value,
		State:        observationState(f, DefaultState(a.Type)),
		Attrs:        a.Attrs,
		ObservedAt:   m.now(),
	}
	if err := m.store.RecordObservation(ctx, obs); err != nil {
		return false, err
	}
	return true, nil
}

// upsertEndpoint maps an Endpoint finding onto the canonical endpoint row,
// keyed (project, method, url) with first/last seen.
func (m *Merger) upsertEndpoint(ctx context.Context, f asset.Finding) error {
	e := endpointFrom(m.cfg.ProjectID, f, m.now())
	if e == nil {
		return nil
	}
	return m.store.UpsertEndpoint(ctx, e)
}

func strAttr(attrs map[string]any, key string) string {
	if attrs == nil {
		return ""
	}
	if v, ok := attrs[key].(string); ok {
		return v
	}
	return ""
}

func intAttr(attrs map[string]any, key string) int {
	if attrs == nil {
		return 0
	}
	if v, ok := attrs[key].(int); ok {
		return v
	}
	if v, ok := attrs[key].(float64); ok {
		return int(v)
	}
	return 0
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// findingIP extracts a network IP from a finding when it carries one.
func findingIP(f asset.Finding) (netip.Addr, bool) {
	var host string
	switch f.Type {
	case asset.TypeIP:
		host = f.Value
	case asset.TypePort, asset.TypeService:
		host, _, _ = strings.Cut(f.Value, "/")
	case asset.TypeCIDR:
		if p, err := netip.ParsePrefix(f.Value); err == nil {
			return p.Addr(), true
		}
		return netip.Addr{}, false
	default:
		return netip.Addr{}, false
	}
	ip, err := netip.ParseAddr(strings.TrimSpace(host))
	if err != nil {
		return netip.Addr{}, false
	}
	return ip, true
}

// DefaultState maps an asset type to its observation state.
func DefaultState(t asset.Type) string {
	switch t {
	case asset.TypePort:
		return "open"
	case asset.TypeURL, asset.TypeService, asset.TypeWebApp, asset.TypeIP, asset.TypeSubdomain, asset.TypeDomain:
		return "alive"
	default:
		return "present"
	}
}

// observationState specializes the observation idempotency key for JS document
// findings. The scan/stage/subject keys stay unchanged; the state becomes
// "js_body:<sha256>", so one unchanged JS URL cannot create duplicate logical
// versions while a changed body preserves the prior observation and blob.
func observationState(f asset.Finding, fallback string) string {
	if f.Source != "js_document" || f.Content == nil || f.Content.Hash == "" {
		return fallback
	}
	return "js_body:" + f.Content.Hash
}
