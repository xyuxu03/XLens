package platform

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/audit"
	"github.com/xyuxu/xlens/internal/netx"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service/contract"
)

// ProxyDirect is the egress_policy.proxy_id sentinel meaning explicit direct
// egress (bypassing the platform default).
const ProxyDirect = "direct"

// DefaultProxyView is the console/agent view of the platform default proxy.
type DefaultProxyView struct {
	// ID is the default proxy pool entry ("" = no default → direct).
	ID string `json:"id"`
	// Name/URL resolve to "" when no default is set.
	Name string `json:"name"`
	URL  string `json:"url"`
}

// ProxyService manages the platform outbound-proxy pool (the successor of
// the yaml proxy.url / its DB override): named proxy endpoints in the DB,
// fully console-managed. One entry is the platform default (settings KV
// proxy.default_id); projects override per-project via
// egress_policy.proxy_id ("" = default, "direct" = direct, "<id>" = entry).
// The ScanService resolves through here at scan-creation time, so pool
// changes apply to new scans without a restart.
type ProxyService struct {
	store    model.ProxyStore
	settings contract.SettingsStore // nil = no default persistence (degrades to no default)
	projects asset.ProjectStore
	log      *slog.Logger
	audit    *AuditService
	now      func() time.Time
}

// NewProxyService builds the proxy-pool service. store is required; settings
// and projects are optional (nil settings = no default can be persisted,
// nil projects = delete guards skip the reference check).
func NewProxyService(store model.ProxyStore, settings contract.SettingsStore, projects asset.ProjectStore, log *slog.Logger) *ProxyService {
	if log == nil {
		log = slog.Default()
	}
	return &ProxyService{store: store, settings: settings, projects: projects, log: log, now: time.Now}
}

// WithAudit wires the audit recorder for pool changes.
func (s *ProxyService) WithAudit(a *AuditService) *ProxyService { s.audit = a; return s }

// WithClock overrides the clock (tests).
func (s *ProxyService) WithClock(now func() time.Time) *ProxyService { s.now = now; return s }

// CreateProxyRequest is the proxy create/update payload.
type CreateProxyRequest struct {
	Name    string `json:"name"`
	URL     string `json:"url"`
	Note    string `json:"note,omitempty"`
	Enabled *bool  `json:"enabled,omitempty"`
}

func (r *CreateProxyRequest) normalized() (name, url, note string, enabled bool, err error) {
	name = strings.TrimSpace(r.Name)
	url = strings.TrimSpace(r.URL)
	note = strings.TrimSpace(r.Note)
	enabled = r.Enabled == nil || *r.Enabled
	if name == "" {
		return "", "", "", false, contract.Invalid("proxy name is required")
	}
	if url == "" {
		return "", "", "", false, contract.Invalid("proxy url is required")
	}
	if err := netx.Validate(url); err != nil {
		return "", "", "", false, contract.Invalid("invalid proxy url: " + err.Error())
	}
	return name, url, note, enabled, nil
}

// List returns the pool ordered by name.
func (s *ProxyService) List(ctx context.Context) ([]*model.Proxy, error) {
	return s.store.ListProxies(ctx)
}

// Get returns one pool entry by id.
func (s *ProxyService) Get(ctx context.Context, id string) (*model.Proxy, error) {
	return s.store.GetProxy(ctx, id)
}

// Create validates and adds a pool entry.
func (s *ProxyService) Create(ctx context.Context, req CreateProxyRequest) (*model.Proxy, error) {
	name, url, note, enabled, err := req.normalized()
	if err != nil {
		return nil, err
	}
	if err := s.checkNameFree(ctx, name, ""); err != nil {
		return nil, err
	}
	now := s.now().UTC()
	p := &model.Proxy{
		ID: "pxy_" + uuid.NewString(), Name: name, URL: url,
		Scheme: netx.Scheme(url), Enabled: enabled, Note: note,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := s.store.CreateProxy(ctx, p); err != nil {
		return nil, err
	}
	s.audit.Record(ctx, audit.ActionProxyCreated, "proxy", p.ID, name+" "+RedactProxyURL(url))
	return p, nil
}

// Update replaces a pool entry's definition.
func (s *ProxyService) Update(ctx context.Context, id string, req CreateProxyRequest) (*model.Proxy, error) {
	name, url, note, enabled, err := req.normalized()
	if err != nil {
		return nil, err
	}
	cur, err := s.store.GetProxy(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := s.checkNameFree(ctx, name, cur.ID); err != nil {
		return nil, err
	}
	cur.Name, cur.URL, cur.Note, cur.Enabled = name, url, note, enabled
	cur.Scheme = netx.Scheme(url)
	cur.UpdatedAt = s.now().UTC()
	if err := s.store.UpdateProxy(ctx, cur); err != nil {
		return nil, err
	}
	s.audit.Record(ctx, audit.ActionProxyUpdated, "proxy", cur.ID, name+" "+RedactProxyURL(url))
	return cur, nil
}

// checkNameFree rejects duplicate names (the database UNIQUE constraint
// would too, but a friendly validation error beats a driver error string).
func (s *ProxyService) checkNameFree(ctx context.Context, name, ignoreID string) error {
	pool, err := s.store.ListProxies(ctx)
	if err != nil {
		return err
	}
	for _, p := range pool {
		if p.ID != ignoreID && p.Name == name {
			return contract.Invalid(fmt.Sprintf("proxy name %q already exists", name))
		}
	}
	return nil
}

// Delete removes a pool entry. It refuses when a project still selects the
// entry (egress_policy.proxy_id) — the operator must reassign those projects
// first. When the entry is the platform default the default is cleared.
func (s *ProxyService) Delete(ctx context.Context, id string) error {
	if _, err := s.store.GetProxy(ctx, id); err != nil {
		return err
	}
	if s.projects != nil {
		var refs []string
		projs, err := s.projects.ListProjects(ctx)
		if err != nil {
			return err
		}
		for _, p := range projs {
			if pid, _ := p.EgressPolicy["proxy_id"].(string); pid == id {
				refs = append(refs, p.Name)
			}
		}
		if len(refs) > 0 {
			return contract.Invalid("proxy is in use by projects: " + strings.Join(refs, ", "))
		}
	}
	if d, err := s.Default(ctx); err == nil && d != nil && d.ID == id {
		if _, err := s.SetDefault(ctx, ""); err != nil {
			return err
		}
	}
	if err := s.store.DeleteProxy(ctx, id); err != nil {
		return err
	}
	s.audit.Record(ctx, audit.ActionProxyDeleted, "proxy", id, "(deleted)")
	return nil
}

// Default returns the platform default proxy view (no default = zero view).
func (s *ProxyService) Default(ctx context.Context) (*DefaultProxyView, error) {
	if s.settings == nil {
		return &DefaultProxyView{}, nil
	}
	v, set, err := s.settings.GetSetting(ctx, contract.SettingProxyDefaultID)
	if err != nil {
		return nil, err
	}
	if !set || v == "" {
		return &DefaultProxyView{}, nil
	}
	p, err := s.store.GetProxy(ctx, v)
	if err != nil {
		// Stale default (entry deleted): treat as no default.
		return &DefaultProxyView{}, nil
	}
	return &DefaultProxyView{ID: p.ID, Name: p.Name, URL: p.URL}, nil
}

// SetDefault sets the platform default proxy. id "" clears it; a non-empty
// id must reference an existing, enabled entry.
func (s *ProxyService) SetDefault(ctx context.Context, id string) (*DefaultProxyView, error) {
	id = strings.TrimSpace(id)
	if id != "" {
		p, err := s.store.GetProxy(ctx, id)
		if err != nil {
			return nil, contract.Invalid("unknown proxy " + id)
		}
		if !p.Enabled {
			return nil, contract.Invalid("proxy " + p.Name + " is disabled")
		}
	}
	if s.settings == nil {
		return nil, contract.Invalid("settings store unavailable")
	}
	if err := s.settings.SetSetting(ctx, contract.SettingProxyDefaultID, id); err != nil {
		return nil, err
	}
	s.audit.Record(ctx, audit.ActionProxyDefaultUpdated, "settings", contract.SettingProxyDefaultID, displayDefault(id, s.store, ctx))
	return s.Default(ctx)
}

// DefaultConfigured reports whether a platform default proxy is set (drives
// the capabilities flag so the console can present proxy options sensibly).
func (s *ProxyService) DefaultConfigured(ctx context.Context) bool {
	d, err := s.Default(ctx)
	return err == nil && d != nil && d.URL != ""
}

// ResolveEffective maps a project's egress_policy.proxy_id selection onto the
// outbound proxy URL ("" = direct):
//   - ""            → the platform default (itself "" when unset)
//   - "direct"      → explicit direct egress
//   - "<pool id>"   → that entry's URL; a missing/disabled entry falls back
//     to the platform default (scans must not fail on a stale reference)
func (s *ProxyService) ResolveEffective(ctx context.Context, proxyID string) string {
	switch proxyID {
	case ProxyDirect:
		return ""
	case "":
		d, err := s.Default(ctx)
		if err != nil || d == nil {
			return ""
		}
		return d.URL
	default:
		p, err := s.store.GetProxy(ctx, proxyID)
		if err == nil && p != nil && p.Enabled {
			return p.URL
		}
		s.log.Warn("project proxy unavailable, falling back to platform default", "proxy_id", proxyID, "err", errStr(err))
		d, derr := s.Default(ctx)
		if derr != nil || d == nil {
			return ""
		}
		return d.URL
	}
}

// Exists reports whether a pool entry id is present (egress validation).
func (s *ProxyService) Exists(ctx context.Context, id string) bool {
	_, err := s.store.GetProxy(ctx, id)
	return err == nil
}

// ValidateProxyID checks an egress_policy.proxy_id value: "", "direct" or an
// existing pool entry. Nil service = format check only.
func ValidateProxyID(ctx context.Context, proxies *ProxyService, id string) error {
	if id == "" || id == ProxyDirect {
		return nil
	}
	if proxies == nil {
		return nil
	}
	if !proxies.Exists(ctx, id) {
		return contract.Invalid("egress.proxy_id: unknown proxy " + id)
	}
	return nil
}

func errStr(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// RedactProxyURL strips proxy userinfo and credential-bearing query values for
// viewer responses, logs and audit records. The persisted URL is never changed.
func RedactProxyURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "******"
	}
	u.User = nil
	q := u.Query()
	for key := range q {
		normalized := strings.NewReplacer("_", "", "-", "").Replace(strings.ToLower(key))
		switch normalized {
		case "auth", "authorization", "token", "accesstoken", "apikey", "key", "secret", "password", "passwd", "credential", "signature", "sig":
			q.Set(key, "******")
		}
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func displayDefault(id string, store model.ProxyStore, ctx context.Context) string {
	if id == "" {
		return "(cleared default)"
	}
	if p, err := store.GetProxy(ctx, id); err == nil {
		return p.Name + " " + RedactProxyURL(p.URL)
	}
	return id
}

// ErrProxyNotFound is exported for callers distinguishing not-found from
// store failures (currently unused; kept for API error mapping symmetry).
var ErrProxyNotFound = errors.New("proxy not found")

// SettingsStore exposes the settings KV the pool reads its default entry from.
// RuntimeSettings (service aggregate) reuses it instead of holding a second
// reference to the same store.
func (s *ProxyService) SettingsStore() contract.SettingsStore { return s.settings }
