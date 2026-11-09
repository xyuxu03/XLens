package service

import (
	"context"
	"encoding/json"
	"net/netip"
	"strings"

	"github.com/xyuxu/xlens/internal/scanner/policy"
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

type RuntimeConfigService struct{ store SettingsStore }

func NewRuntimeConfigService(store SettingsStore) *RuntimeConfigService {
	return &RuntimeConfigService{store: store}
}

func (s *RuntimeConfigService) Config(ctx context.Context) (RuntimeConfig, error) {
	cfg := RuntimeConfig{DefaultPreset: policy.PresetNormal}
	if s.store == nil {
		return cfg, nil
	}
	raw, ok, err := s.store.GetSetting(ctx, runtimeConfigSettingKey)
	if err != nil || !ok {
		return cfg, err
	}
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return RuntimeConfig{}, errValidation("stored scan runtime config is invalid")
	}
	return cfg, nil
}

func (s *RuntimeConfigService) Update(ctx context.Context, cfg RuntimeConfig) error {
	cfg.DefaultPreset = strings.TrimSpace(cfg.DefaultPreset)
	if cfg.DefaultPreset == "" {
		cfg.DefaultPreset = policy.PresetNormal
	}
	if _, err := policy.Preset(cfg.DefaultPreset); err != nil {
		return errValidation(err.Error())
	}
	if cfg.Concurrency < 0 || cfg.Concurrency > 10000 || cfg.QPS < 0 || cfg.PPS < 0 {
		return errValidation("invalid execution limits")
	}
	cfg.BlockedDomains = normalizeBlockedDomains(cfg.BlockedDomains)
	for _, raw := range cfg.BlockedCIDRs {
		if _, err := netip.ParsePrefix(strings.TrimSpace(raw)); err != nil {
			return errValidation("invalid blocked CIDR " + raw)
		}
	}
	if s.store == nil {
		return errValidation("settings store is not configured")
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

func (c RuntimeConfig) policyDefault() *policy.ScanPolicy {
	if c.Concurrency <= 0 && c.QPS <= 0 && c.PPS <= 0 {
		return nil
	}
	out := &policy.ScanPolicy{Execution: map[string]policy.ExecutionPolicy{}}
	for _, item := range ListCapabilities() {
		out.Execution[item.Name] = policy.ExecutionPolicy{Concurrency: c.Concurrency, QPS: c.QPS, PPS: c.PPS}
	}
	return out
}
