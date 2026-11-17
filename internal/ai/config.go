package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const settingsKey = "ai.runtime"

// maxPersonaLength bounds the character card persisted with the runtime
// config; it is prepended to every chat system prompt, so it must stay small
// enough not to crowd out the tool protocol.
const maxPersonaLength = 4000

type Config struct {
	Enabled     bool   `json:"enabled"`
	Provider    string `json:"provider"`
	BaseURL     string `json:"base_url"`
	Model       string `json:"model"`
	APIKey      string `json:"api_key,omitempty"`
	ClearAPIKey bool   `json:"clear_api_key,omitempty"`
	// AllowPrivate explicitly permits loopback/private/link-local model
	// endpoints. The default denies them at configuration and dial time.
	AllowPrivate    bool `json:"allow_private,omitempty"`
	TimeoutSeconds  int  `json:"timeout_seconds"`
	MaxOutputTokens int  `json:"max_output_tokens"`
	// Persona is an optional character card (e.g. a 鲸鱼娘-style roleplay
	// description) applied only to the chat surface; empty keeps the default
	// neutral assistant voice.
	Persona string `json:"persona,omitempty"`
}

type PublicConfig struct {
	Enabled         bool   `json:"enabled"`
	Provider        string `json:"provider"`
	BaseURL         string `json:"base_url"`
	Model           string `json:"model"`
	APIKeySet       bool   `json:"api_key_set"`
	AllowPrivate    bool   `json:"allow_private"`
	TimeoutSeconds  int    `json:"timeout_seconds"`
	MaxOutputTokens int    `json:"max_output_tokens"`
	Persona         string `json:"persona,omitempty"`
}

func defaultConfig() Config {
	return Config{
		Provider: "openai", BaseURL: "https://api.openai.com/v1",
		TimeoutSeconds: 60, MaxOutputTokens: 2048,
	}
}

func (c Config) public() PublicConfig {
	return PublicConfig{
		Enabled: c.Enabled, Provider: c.Provider, BaseURL: c.BaseURL, Model: c.Model,
		APIKeySet: c.APIKey != "", AllowPrivate: c.AllowPrivate, TimeoutSeconds: c.TimeoutSeconds, MaxOutputTokens: c.MaxOutputTokens,
		Persona: c.Persona,
	}
}

func (c Config) validate() error {
	if c.Provider != "openai" {
		return fmt.Errorf("%w: provider must be openai", ErrInvalidInput)
	}
	if c.Enabled {
		if strings.TrimSpace(c.Model) == "" {
			return fmt.Errorf("%w: model is required", ErrInvalidInput)
		}
		u, err := url.Parse(c.BaseURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
			return fmt.Errorf("%w: base_url must be an http(s) URL without userinfo", ErrInvalidInput)
		}
	}
	if c.TimeoutSeconds < 5 || c.TimeoutSeconds > 600 {
		return fmt.Errorf("%w: timeout_seconds must be between 5 and 600", ErrInvalidInput)
	}
	if c.MaxOutputTokens < 128 || c.MaxOutputTokens > 32768 {
		return fmt.Errorf("%w: max_output_tokens must be between 128 and 32768", ErrInvalidInput)
	}
	if len(c.Persona) > maxPersonaLength {
		return fmt.Errorf("%w: persona must be at most %d bytes", ErrInvalidInput, maxPersonaLength)
	}
	return nil
}

func (s *Service) Config(ctx context.Context) (PublicConfig, error) {
	cfg, err := s.loadConfig(ctx)
	return cfg.public(), err
}

func (s *Service) UpdateConfig(ctx context.Context, cfg Config) (PublicConfig, error) {
	if s.settings == nil {
		return PublicConfig{}, fmt.Errorf("%w: settings store is unavailable", ErrInvalidInput)
	}
	current, err := s.loadConfig(ctx)
	if err != nil {
		return PublicConfig{}, err
	}
	clearKey := cfg.ClearAPIKey
	cfg.ClearAPIKey = false
	cfg.Provider = strings.ToLower(strings.TrimSpace(cfg.Provider))
	cfg.BaseURL = strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if !clearKey && cfg.APIKey == "" && modelOrigin(cfg.BaseURL) != "" && modelOrigin(cfg.BaseURL) == modelOrigin(current.BaseURL) {
		// Saved credentials are bound to their exact origin. Path-only changes
		// may reuse them; scheme/host/effective-port changes may not.
		cfg.APIKey = current.APIKey
	}
	if clearKey {
		cfg.APIKey = ""
	}
	cfg.Model = strings.TrimSpace(cfg.Model)
	cfg.Persona = strings.TrimSpace(cfg.Persona)
	if err := cfg.validate(); err != nil {
		return PublicConfig{}, err
	}
	// #nosec G117 -- the key is intentionally persisted in settings and is never exposed by public APIs.
	raw, err := json.Marshal(cfg)
	if err != nil {
		return PublicConfig{}, err
	}
	if err := s.settings.SetSetting(ctx, settingsKey, string(raw)); err != nil {
		return PublicConfig{}, err
	}
	return cfg.public(), nil
}

func (s *Service) loadConfig(ctx context.Context) (Config, error) {
	cfg := defaultConfig()
	if s.settings == nil {
		return cfg, nil
	}
	raw, ok, err := s.settings.GetSetting(ctx, settingsKey)
	if err != nil || !ok {
		return cfg, err
	}
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return Config{}, fmt.Errorf("stored ai config: %w", err)
	}
	return cfg, nil
}

func (c Config) Timeout() time.Duration {
	return time.Duration(c.TimeoutSeconds) * time.Second
}
