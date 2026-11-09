package service

import (
	"context"
)

// SettingsStore is the persistence seam for runtime settings: a DB-backed KV
// layer whose values survive restarts (no yaml fallback — the proxy pool and
// capture config live here, fully console-managed).
type SettingsStore interface {
	GetSetting(ctx context.Context, key string) (value string, set bool, err error)
	SetSetting(ctx context.Context, key, value string) error
	DeleteSetting(ctx context.Context, key string) error
}

// Runtime setting keys (the settings KV table).
const (
	// SettingProxyDefaultID is the platform-default proxy pool entry (""
	// = no default → direct egress unless a project picks an entry).
	SettingProxyDefaultID = "proxy.default_id"
)

// RuntimeSettings exposes the shared settings store already retained by the
// proxy service. It lets cross-cutting MCP policy reuse the same DB-backed KV
// persistence without adding another store to Services' construction path.
// Nil means this minimal service set has no settings persistence.
func (s *Services) RuntimeSettings() SettingsStore {
	if s == nil || s.Proxies == nil {
		return nil
	}
	return s.Proxies.settings
}
