package platform

import (
	"context"
	"encoding/json"
	"net/netip"
	"strings"

	"github.com/xyuxu/xlens/internal/scanner/pipeline"
	"github.com/xyuxu/xlens/internal/scanner/policy"
	"github.com/xyuxu/xlens/internal/service/contract"
)

const runtimeConfigSettingKey = "scan.runtime"

// RuntimeConfig contains console-managed defaults for NEW scans. Existing scan
// and job snapshots remain immutable.
type RuntimeConfig struct {
	DefaultPreset  string   `json:"default_preset"`
	Concurrency    int      `json:"concurrency"`
	QPS            float64  `json:"qps"`
	PPS            int      `json:"pps"`
	BlockedDomains []string `json:"blocked_domains"`
	BlockedCIDRs   []string `json:"blocked_cidrs"`
}

type RuntimeConfigService struct {
	store         contract.SettingsStore
	defaultPreset string
}

func NewRuntimeConfigService(store contract.SettingsStore) *RuntimeConfigService {
	return &RuntimeConfigService{store: store, defaultPreset: policy.PresetNormal}
}

// WithDefaultPreset wires policy.default_preset into console-free scan creation.
// A stored console value still takes precedence for subsequent scans.
func (s *RuntimeConfigService) WithDefaultPreset(preset string) *RuntimeConfigService {
	preset = strings.TrimSpace(preset)
	if _, err := policy.Preset(preset); err == nil {
		s.defaultPreset = preset
	}
	return s
}

func (s *RuntimeConfigService) Config(ctx context.Context) (RuntimeConfig, error) {
	cfg := RuntimeConfig{DefaultPreset: s.defaultPreset}
	if s.store == nil {
		return cfg, nil
	}
	raw, ok, err := s.store.GetSetting(ctx, runtimeConfigSettingKey)
	if err != nil || !ok {
		return cfg, err
	}
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return RuntimeConfig{}, contract.Invalid("stored scan runtime config is invalid")
	}
	if strings.TrimSpace(cfg.DefaultPreset) == "" {
		cfg.DefaultPreset = s.defaultPreset
	}
	return cfg, nil
}

func (s *RuntimeConfigService) Update(ctx context.Context, cfg RuntimeConfig) error {
	cfg.DefaultPreset = strings.TrimSpace(cfg.DefaultPreset)
	if cfg.DefaultPreset == "" {
		cfg.DefaultPreset = s.defaultPreset
	}
	if _, err := policy.Preset(cfg.DefaultPreset); err != nil {
		return contract.Invalid(err.Error())
	}
	if cfg.Concurrency < 0 || cfg.Concurrency > 10000 || cfg.QPS < 0 || cfg.PPS < 0 {
		return contract.Invalid("invalid execution limits")
	}
	cfg.BlockedDomains = normalizeBlockedDomains(cfg.BlockedDomains)
	for _, raw := range cfg.BlockedCIDRs {
		if _, err := netip.ParsePrefix(strings.TrimSpace(raw)); err != nil {
			return contract.Invalid("invalid blocked CIDR " + raw)
		}
	}
	if s.store == nil {
		return contract.Invalid("settings store is not configured")
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return s.store.SetSetting(ctx, runtimeConfigSettingKey, string(raw))
}

func normalizeBlockedDomains(input []string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(input))
	for _, raw := range input {
		domain := strings.ToLower(strings.TrimSpace(strings.TrimSuffix(raw, ".")))
		domain = strings.TrimPrefix(domain, "*.")
		if domain == "" || strings.ContainsAny(domain, "/:@\x00") {
			continue
		}
		if _, dup := seen[domain]; dup {
			continue
		}
		seen[domain] = struct{}{}
		out = append(out, domain)
	}
	return out
}

func (c RuntimeConfig) PolicyDefault() *policy.ScanPolicy {
	if c.Concurrency <= 0 && c.QPS <= 0 && c.PPS <= 0 {
		return nil
	}
	out := &policy.ScanPolicy{Execution: map[string]policy.ExecutionPolicy{}}
	for _, name := range pipeline.CapabilityNames() {
		out.Execution[name] = policy.ExecutionPolicy{Concurrency: c.Concurrency, QPS: c.QPS, PPS: c.PPS}
	}
	return out
}
