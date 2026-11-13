package contract

import "context"

// SettingsStore is the console-managed settings KV persistence surface.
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
