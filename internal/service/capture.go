package service

import (
	"context"
	"log/slog"
	"net"
	"strings"
	"sync"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/audit"
)

// DefaultCaptureListen is the capture-proxy bind address until configured
// otherwise (loopback — the proxy itself has no authentication).
const DefaultCaptureListen = "127.0.0.1:8888"

// CaptureRuntime is the PD-free runtime surface of the embedded capture
// adapter (implemented by adapter/capture.Service, glued in cmd): one live
// listener plus its status/CA. The manager owns at most one instance.
type CaptureRuntime interface {
	Status() capability.CaptureStatus
	CAPEM() ([]byte, error)
	Close()
}

// CaptureStarter builds and starts the MITM listener for a resolved project
// and listen address. Glued in cmd (the adapter stays out of the service
// layer for the layering rules, ADR 0012 §A.9).
type CaptureStarter func(proj *asset.Project, listen string) (CaptureRuntime, error)

// CaptureConfig is the persisted capture-proxy config (settings KV; the
// former yaml proxy.capture_* keys, now console-managed).
type CaptureConfig struct {
	Enabled bool
	Listen  string
	// Project is the attribution project ref (id or public seq).
	Project string
}

// CaptureConfigView is the console view: live status plus the configured
// ref and the last apply error (start failures must be visible).
type CaptureConfigView struct {
	capability.CaptureStatus
	// Project is the configured attribution ref (id or seq, as stored).
	Project string `json:"project"`
	// LastError is the most recent start/apply failure ("" = healthy).
	LastError string `json:"last_error,omitempty"`
}

// CaptureService manages the embedded traffic-capture proxy (ADR 0012) at
// RUNTIME: the config lives in the settings KV (no yaml) and SetConfig
// starts/stops/restarts the listener live. Nil-safe: an unwired service
// surfaces as disabled instead of erroring.
type CaptureService struct {
	mu       sync.Mutex
	settings SettingsStore
	projects *ProjectService
	starter  CaptureStarter
	log      *slog.Logger
	audit    *AuditService

	run     CaptureRuntime // nil = listener stopped
	cfg     CaptureConfig
	lastErr string
}

// NewCaptureService builds the capture manager. settings holds the config;
// projects resolves the attribution project; starter builds the listener.
func NewCaptureService(settings SettingsStore, projects *ProjectService, starter CaptureStarter, log *slog.Logger) *CaptureService {
	if log == nil {
		log = slog.Default()
	}
	return &CaptureService{settings: settings, projects: projects, starter: starter, log: log}
}

// WithAudit wires the audit recorder for config changes.
func (s *CaptureService) WithAudit(a *AuditService) *CaptureService { s.audit = a; return s }

// Boot loads the persisted config and (when enabled) starts the listener.
// A start failure logs and keeps the platform booting: a runtime misconfig
// must not take the whole service down; Status/Config surface lastErr.
func (s *CaptureService) Boot(ctx context.Context) {
	cfg := s.loadConfig(ctx)
	if !cfg.Enabled {
		return
	}
	if err := s.apply(ctx, cfg); err != nil {
		s.log.Error("traffic capture boot failed", "err", err, "listen", cfg.Listen, "project", cfg.Project)
	}
}

// loadConfig reads the settings KV with defaults (capture off, loopback).
func (s *CaptureService) loadConfig(ctx context.Context) CaptureConfig {
	cfg := CaptureConfig{Listen: DefaultCaptureListen}
	if s.settings == nil {
		return cfg
	}
	if v, set, err := s.settings.GetSetting(ctx, SettingCaptureEnabled); err == nil && set {
		cfg.Enabled = v == "true"
	}
	if v, set, err := s.settings.GetSetting(ctx, SettingCaptureListen); err == nil && set {
		if l := strings.TrimSpace(v); l != "" {
			cfg.Listen = l
		}
	}
	if v, set, err := s.settings.GetSetting(ctx, SettingCaptureProject); err == nil && set {
		cfg.Project = strings.TrimSpace(v)
	}
	return cfg
}

// SetCaptureConfigRequest replaces the capture config.
type SetCaptureConfigRequest struct {
	Enabled *bool  `json:"enabled"`
	Listen  string `json:"listen"`
	Project string `json:"project"`
}

// Config reports the current config + live status.
func (s *CaptureService) Config(ctx context.Context) *CaptureConfigView {
	if s == nil {
		return &CaptureConfigView{CaptureStatus: capability.CaptureStatus{}, Project: ""}
	}
	s.mu.Lock()
	cfg, lastErr, run := s.cfg, s.lastErr, s.run
	s.mu.Unlock()
	st := capability.CaptureStatus{Enabled: cfg.Enabled, Listen: cfg.Listen, ProjectID: cfg.Project}
	if run != nil {
		st = run.Status()
	}
	return &CaptureConfigView{CaptureStatus: st, Project: cfg.Project, LastError: lastErr}
}

// SetConfig validates, persists and applies the config live:
// enable → start; disable → stop; listen/project change → restart. The
// config is persisted even when the start fails (the error is returned and
// visible in Config/Status, and a corrected re-apply recovers).
func (s *CaptureService) SetConfig(ctx context.Context, req SetCaptureConfigRequest) (*CaptureConfigView, error) {
	if s == nil {
		return nil, errValidation("capture service unavailable")
	}
	if s.settings == nil {
		return nil, errValidation("settings store unavailable")
	}
	next := CaptureConfig{
		Enabled: req.Enabled != nil && *req.Enabled,
		Listen:  strings.TrimSpace(req.Listen),
		Project: strings.TrimSpace(req.Project),
	}
	if next.Listen == "" {
		next.Listen = DefaultCaptureListen
	}
	if next.Enabled {
		if _, _, err := net.SplitHostPort(next.Listen); err != nil {
			return nil, errValidation("capture.listen: " + err.Error())
		}
		if next.Project == "" {
			return nil, errValidation("capture.project is required when capture is enabled")
		}
		if s.projects == nil {
			return nil, errValidation("project store unavailable")
		}
		if _, err := s.projects.ResolveID(ctx, next.Project); err != nil {
			return nil, errValidation("capture.project: " + err.Error())
		}
	}
	if err := s.settings.SetSetting(ctx, SettingCaptureEnabled, boolKV(next.Enabled)); err != nil {
		return nil, err
	}
	if err := s.settings.SetSetting(ctx, SettingCaptureListen, next.Listen); err != nil {
		return nil, err
	}
	if err := s.settings.SetSetting(ctx, SettingCaptureProject, next.Project); err != nil {
		return nil, err
	}
	s.audit.Record(ctx, audit.ActionCaptureUpdated, "settings", SettingCaptureEnabled,
		displayCapture(next))
	if err := s.apply(ctx, next); err != nil {
		return s.Config(ctx), err
	}
	return s.Config(ctx), nil
}

// apply transitions the runtime to cfg under the lock: start/stop/restart.
func (s *CaptureService) apply(ctx context.Context, cfg CaptureConfig) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !cfg.Enabled {
		s.stopLocked()
		s.cfg, s.lastErr = cfg, ""
		s.log.Info("traffic capture disabled")
		return nil
	}
	if s.run != nil && s.cfg.Listen == cfg.Listen && s.cfg.Project == cfg.Project {
		s.cfg = cfg
		return nil
	}
	s.stopLocked()
	rt, err := s.startLocked(ctx, cfg)
	s.cfg = cfg // remember the requested state either way
	if err != nil {
		s.lastErr = err.Error()
		return errValidation("capture start failed: " + err.Error())
	}
	s.run, s.lastErr = rt, ""
	s.log.Info("traffic capture enabled", "listen", cfg.Listen, "project", cfg.Project)
	return nil
}

// startLocked resolves the attribution project and starts the listener.
func (s *CaptureService) startLocked(ctx context.Context, cfg CaptureConfig) (CaptureRuntime, error) {
	if s.projects == nil || s.starter == nil {
		return nil, errValidation("capture runtime not wired")
	}
	projID, err := s.projects.ResolveID(ctx, cfg.Project)
	if err != nil {
		return nil, err
	}
	proj, err := s.projects.Get(ctx, projID)
	if err != nil {
		return nil, err
	}
	return s.starter(proj, cfg.Listen)
}

func (s *CaptureService) stopLocked() {
	if s.run != nil {
		s.run.Close()
		s.run = nil
	}
}

// Status reports the live capture-proxy state (disabled when off/unwired).
func (s *CaptureService) Status() capability.CaptureStatus {
	if s == nil {
		return capability.CaptureStatus{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.run != nil {
		return s.run.Status()
	}
	return capability.CaptureStatus{Enabled: s.cfg.Enabled, Listen: s.cfg.Listen, ProjectID: s.cfg.Project}
}

// CAPEM returns the MITM root certificate (nil-safe; needs the listener).
func (s *CaptureService) CAPEM() ([]byte, error) {
	if s == nil {
		return nil, errValidation("traffic capture is not enabled")
	}
	s.mu.Lock()
	rt := s.run
	s.mu.Unlock()
	if rt == nil {
		return nil, errValidation("traffic capture is not running")
	}
	return rt.CAPEM()
}

// Close stops the listener (registered as a shutdown closer in cmd).
func (s *CaptureService) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopLocked()
}

func boolKV(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

func displayCapture(cfg CaptureConfig) string {
	proj := cfg.Project
	if proj == "" {
		proj = "(unset)"
	}
	state := "disabled"
	if cfg.Enabled {
		state = "enabled"
	}
	return state + " " + cfg.Listen + " → " + proj
}
