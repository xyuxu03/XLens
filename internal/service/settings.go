package service

import (
	"context"

	"github.com/xyuxu/xlens/internal/core/audit"
	"github.com/xyuxu/xlens/internal/netx"
)

// SettingsStore is the persistence seam for runtime settings overrides
// (DB-backed; values take precedence over xlens.yaml and survive restarts).
type SettingsStore interface {
	GetSetting(ctx context.Context, key string) (value string, set bool, err error)
	SetSetting(ctx context.Context, key, value string) error
	DeleteSetting(ctx context.Context, key string) error
}

// SettingProxyURL is the runtime override key for the global outbound proxy
// (overrides config proxy.url).
const SettingProxyURL = "proxy.url"

// ProxySettingView is the console/agent view of the effective global proxy.
type ProxySettingView struct {
	// URL is the effective outbound proxy: the override when set, else the
	// yaml value; "" = direct egress.
	URL string `json:"url"`
	// Source is where URL came from: "override" (DB) | "yaml" | "none".
	Source string `json:"source"`
	// YAMLURL is the static config value (shown so the operator sees what the
	// override is shadowing / what clearing the override resumes).
	YAMLURL string `json:"yaml_url"`
}

// SettingsService manages runtime settings overrides (currently: the global
// outbound proxy). The ScanService reads the effective proxy from here via a
// provider, so changes apply to new scans without a restart.
type SettingsService struct {
	store   SettingsStore // nil = overrides unavailable (yaml is authoritative)
	yamlURL string
	// audit records settings changes; nil-safe.
	audit *AuditService
}

// NewSettingsService builds the settings service. store is the KV override
// backend (nil tolerated: service degrades to yaml-only, writes rejected).
func NewSettingsService(store SettingsStore, yamlURL string) *SettingsService {
	return &SettingsService{store: store, yamlURL: yamlURL}
}

// WithAudit wires the audit recorder for settings changes.
func (s *SettingsService) WithAudit(a *AuditService) *SettingsService { s.audit = a; return s }

// Proxy returns the effective global proxy and its source.
func (s *SettingsService) Proxy(ctx context.Context) (*ProxySettingView, error) {
	if s.store == nil {
		return &ProxySettingView{URL: s.yamlURL, Source: sourceOf(s.yamlURL), YAMLURL: s.yamlURL}, nil
	}
	v, set, err := s.store.GetSetting(ctx, SettingProxyURL)
	if err != nil {
		return nil, err
	}
	if set {
		// A stored override wins — including "" (explicit direct egress).
		return &ProxySettingView{URL: v, Source: "override", YAMLURL: s.yamlURL}, nil
	}
	return &ProxySettingView{URL: s.yamlURL, Source: sourceOf(s.yamlURL), YAMLURL: s.yamlURL}, nil
}

// SetProxy validates and stores the override. An empty url is a valid
// override meaning "direct egress" (explicitly shadows a yaml proxy). Use
// ClearProxy to remove the override and resume the yaml value.
func (s *SettingsService) SetProxy(ctx context.Context, url string) (*ProxySettingView, error) {
	if err := netx.Validate(url); err != nil {
		return nil, errValidation("invalid proxy url: " + err.Error())
	}
	if s.store == nil {
		return nil, errValidation("settings store unavailable")
	}
	if err := s.store.SetSetting(ctx, SettingProxyURL, url); err != nil {
		return nil, err
	}
	s.audit.Record(ctx, audit.ActionSettingsProxyUpdated, "settings", SettingProxyURL, displayProxy(url))
	return s.Proxy(ctx)
}

// ClearProxy removes the override; the yaml value resumes.
func (s *SettingsService) ClearProxy(ctx context.Context) (*ProxySettingView, error) {
	if s.store == nil {
		return nil, errValidation("settings store unavailable")
	}
	if err := s.store.DeleteSetting(ctx, SettingProxyURL); err != nil {
		return nil, err
	}
	s.audit.Record(ctx, audit.ActionSettingsProxyUpdated, "settings", SettingProxyURL, "(cleared override)")
	return s.Proxy(ctx)
}

// displayProxy is the audit detail: the URL when set, "(direct)" for an
// explicit direct override.
func displayProxy(url string) string {
	if url == "" {
		return "(direct)"
	}
	return url
}

func sourceOf(yamlURL string) string {
	if yamlURL == "" {
		return "none"
	}
	return "yaml"
}
