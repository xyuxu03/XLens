package service

import "github.com/xyuxu/xlens/internal/service/contract"

// RuntimeSettings exposes the shared settings store already retained by the
// proxy service. It lets cross-cutting MCP policy reuse the same DB-backed KV
// persistence without adding another store to Services' construction path.
// Nil means this minimal service set has no settings persistence.
func (s *Services) RuntimeSettings() contract.SettingsStore {
	if s == nil || s.Proxies == nil {
		return nil
	}
	return s.Proxies.SettingsStore()
}
