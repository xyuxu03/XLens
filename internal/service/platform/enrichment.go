package platform

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/xyuxu/xlens/internal/enrich/cve"
	"github.com/xyuxu/xlens/internal/enrich/github"
	"github.com/xyuxu/xlens/internal/service/contract"
)

const enrichmentSettingKey = "enrich.sources"

// EnrichmentConfig is the console-managed OSINT credentials. Values are
// persisted in the settings KV, so no yaml edit/restart is required.
type EnrichmentConfig struct {
	GitHubToken string `json:"github_token,omitempty"`
	CVEAPIKey   string `json:"cve_api_key,omitempty"`
}

// EnrichmentStatus is the masked read model returned by the console.
type EnrichmentStatus struct {
	GitHubConfigured bool `json:"github_configured"`
	CVEConfigured    bool `json:"cve_configured"`
}

type EnrichmentService struct {
	store  contract.SettingsStore
	github *github.Client
	cve    *cve.Client
}

func NewEnrichmentService(store contract.SettingsStore, gh *github.Client, cv *cve.Client) *EnrichmentService {
	return &EnrichmentService{store: store, github: gh, cve: cv}
}

func (s *EnrichmentService) Config(ctx context.Context) (EnrichmentConfig, error) {
	var cfg EnrichmentConfig
	if s.store == nil {
		return cfg, nil
	}
	raw, ok, err := s.store.GetSetting(ctx, enrichmentSettingKey)
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		return cfg, err
	}
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return EnrichmentConfig{}, contract.Invalid("stored enrichment config is invalid")
	}
	return cfg, nil
}

func (s *EnrichmentService) Status(ctx context.Context) (EnrichmentStatus, error) {
	cfg, err := s.Config(ctx)
	if err != nil {
		return EnrichmentStatus{}, err
	}
	return EnrichmentStatus{
		GitHubConfigured: strings.TrimSpace(cfg.GitHubToken) != "" || (s.github != nil && s.github.Configured()),
		CVEConfigured:    strings.TrimSpace(cfg.CVEAPIKey) != "",
	}, nil
}

// Update applies the token changes and persists them. An empty value clears
// the credential; "******" keeps the stored value (the console never receives
// the plaintext token).
func (s *EnrichmentService) Update(ctx context.Context, req EnrichmentConfig) (EnrichmentStatus, error) {
	cur, err := s.Config(ctx)
	if err != nil {
		return EnrichmentStatus{}, err
	}
	githubToken := strings.TrimSpace(req.GitHubToken)
	cveKey := strings.TrimSpace(req.CVEAPIKey)
	if githubToken == "******" {
		githubToken = cur.GitHubToken
	}
	if cveKey == "******" {
		cveKey = cur.CVEAPIKey
	}
	cfg := EnrichmentConfig{GitHubToken: githubToken, CVEAPIKey: cveKey}
	if s.store == nil {
		return EnrichmentStatus{}, contract.Invalid("settings store is not configured")
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return EnrichmentStatus{}, err
	}
	if err := s.store.SetSetting(ctx, enrichmentSettingKey, string(raw)); err != nil {
		return EnrichmentStatus{}, err
	}
	if s.github != nil {
		s.github.SetToken(githubToken)
	}
	if s.cve != nil {
		s.cve.SetAPIKey(cveKey)
	}
	return EnrichmentStatus{GitHubConfigured: githubToken != "", CVEConfigured: cveKey != ""}, nil
}
