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
	// Traffic-capture proxy config (formerly yaml proxy.capture_*): the
	// manager starts/stops the listener from these values at runtime.
	SettingCaptureEnabled = "capture.enabled"
	SettingCaptureListen  = "capture.listen"
	SettingCaptureProject = "capture.project"
)
