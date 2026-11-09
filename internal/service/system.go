package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"golang.org/x/mod/semver"
)

const (
	systemLatestReleaseURL = "https://api.github.com/repos/xyuxu/XLens/releases/latest"
	systemUpdateTimeout    = 10 * time.Second
	systemUpdateBodyLimit  = 1 << 20
)

// SystemService provides process, database, backup and release information.
// dbPath and dataDir are local paths; version is the application build stamp.
type SystemService struct {
	db             *sql.DB
	dbPath         string
	dataDir        string
	version        string
	startedAt      time.Time
	vulnConfigured bool

	// updateURL is intentionally not configurable in production. It is a field
	// so package tests can exercise the parser without contacting GitHub.
	updateURL  string
	httpClient *http.Client
}

// NewSystemService builds the system operations service.
func NewSystemService(db *sql.DB, dbPath, dataDir, version string) *SystemService {
	return &SystemService{
		db:         db,
		dbPath:     dbPath,
		dataDir:    dataDir,
		version:    version,
		startedAt:  time.Now(),
		updateURL:  systemLatestReleaseURL,
		httpClient: &http.Client{},
	}
}

// WithVulnConfigured adds the main program's nuclei template pre-flight result.
func (s *SystemService) WithVulnConfigured(configured bool) *SystemService {
	s.vulnConfigured = configured
	return s
}

// SystemHealth is a point-in-time process and persistence health snapshot.
type SystemHealth struct {
	Version        string             `json:"version"`
	UptimeSeconds  int64              `json:"uptime_seconds"`
	DB             SystemDBHealth     `json:"db"`
	Scans          SystemScanHealth   `json:"scans"`
	Jobs           SystemJobHealth    `json:"jobs"`
	Goroutines     int                `json:"goroutines"`
	Memory         SystemMemoryHealth `json:"memory"`
	Disk           *SystemDiskHealth  `json:"disk,omitempty"`
	VulnConfigured bool               `json:"vuln_configured"`
}

// SystemDBHealth reports an actual SQLite ping and its wall-clock latency.
type SystemDBHealth struct {
	OK        bool    `json:"ok"`
	LatencyMS float64 `json:"latency_ms"`
}

// SystemScanHealth reports scans which can still make progress.
type SystemScanHealth struct {
	Active int `json:"active"`
}

// SystemJobHealth reports the requested durable queue states.
type SystemJobHealth struct {
	Queued  int `json:"queued"`
	Running int `json:"running"`
	Failed  int `json:"failed"`
}

// SystemMemoryHealth reports Go heap bytes currently allocated.
type SystemMemoryHealth struct {
	AllocBytes uint64 `json:"alloc_bytes"`
}

// SystemDiskHealth reports space available to unprivileged users on the data
// filesystem. It is omitted on unsupported platforms or if statfs fails.
type SystemDiskHealth struct {
	AvailableBytes uint64 `json:"available_bytes"`
}

// Health returns live process and database counters. No CPU trend is inferred
// or synthesized. Database/query failures are returned to the caller so the
// HTTP layer can degrade the health endpoint instead of claiming readiness.
func (s *SystemService) Health(ctx context.Context) (*SystemHealth, error) {
	h := &SystemHealth{
		Version:        s.version,
		UptimeSeconds:  int64(time.Since(s.startedAt) / time.Second),
		Goroutines:     runtime.NumGoroutine(),
		VulnConfigured: s.vulnConfigured,
	}
	if h.UptimeSeconds < 0 {
		h.UptimeSeconds = 0
	}
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	h.Memory.AllocBytes = mem.Alloc
	if available, ok := systemDiskAvailable(s.dataDir); ok {
		h.Disk = &SystemDiskHealth{AvailableBytes: available}
	}
	if s.db == nil {
		return h, fmt.Errorf("database is not configured")
	}

	started := time.Now()
	if err := s.db.PingContext(ctx); err != nil {
		h.DB.LatencyMS = durationMilliseconds(time.Since(started))
		return h, fmt.Errorf("database ping: %w", err)
	}
	h.DB.OK = true
	h.DB.LatencyMS = durationMilliseconds(time.Since(started))

	if err := s.db.QueryRowContext(ctx, `
SELECT COUNT(*) FROM scan
WHERE status IN ('pending', 'running', 'pausing', 'cancelling')`).Scan(&h.Scans.Active); err != nil {
		return h, fmt.Errorf("count active scans: %w", err)
	}
	if err := s.db.QueryRowContext(ctx, `
SELECT
  COALESCE(SUM(CASE WHEN status = 'queued' THEN 1 ELSE 0 END), 0),
  COALESCE(SUM(CASE WHEN status = 'running' THEN 1 ELSE 0 END), 0),
  COALESCE(SUM(CASE WHEN status = 'failed' THEN 1 ELSE 0 END), 0)
FROM job`).Scan(&h.Jobs.Queued, &h.Jobs.Running, &h.Jobs.Failed); err != nil {
		return h, fmt.Errorf("count jobs: %w", err)
	}
	return h, nil
}

func durationMilliseconds(d time.Duration) float64 {
	return float64(d) / float64(time.Millisecond)
}

// SystemVersion describes the running build and database schema.
type SystemVersion struct {
	Version         string `json:"version"`
	GoVersion       string `json:"go_version"`
	GOOS            string `json:"goos"`
	GOARCH          string `json:"goarch"`
	BuildRevision   string `json:"build_revision,omitempty"`
	BuildTime       string `json:"build_time,omitempty"`
	BuildDirty      bool   `json:"build_dirty"`
	SchemaVersion   int64  `json:"schema_version"`
	ChromeAvailable bool   `json:"chrome_available"`
}

// Version returns build metadata from runtime/debug, the live goose schema
// version, and whether a supported Chrome/Chromium executable is on PATH.
func (s *SystemService) Version(ctx context.Context) (*SystemVersion, error) {
	if s.db == nil {
		return nil, fmt.Errorf("database is not configured")
	}
	schemaVersion, err := systemGooseSchemaVersion(ctx, s.db)
	if err != nil {
		return nil, fmt.Errorf("read goose schema version: %w", err)
	}
	revision, buildTime, dirty := systemBuildInfo()
	return &SystemVersion{
		Version:         s.version,
		GoVersion:       runtime.Version(),
		GOOS:            runtime.GOOS,
		GOARCH:          runtime.GOARCH,
		BuildRevision:   revision,
		BuildTime:       buildTime,
		BuildDirty:      dirty,
		SchemaVersion:   schemaVersion,
		ChromeAvailable: systemChromeAvailable(),
	}, nil
}

func systemBuildInfo() (revision, buildTime string, dirty bool) {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "", "", false
	}
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			revision = setting.Value
		case "vcs.time":
			buildTime = setting.Value
		case "vcs.modified":
			dirty, _ = strconv.ParseBool(setting.Value)
		}
	}
	return revision, buildTime, dirty
}

func systemChromeAvailable() bool {
	for _, name := range []string{
		"google-chrome", "google-chrome-stable", "chromium", "chromium-browser",
		"chrome", "chrome-headless-shell",
	} {
		if _, err := exec.LookPath(name); err == nil {
			return true
		}
	}
	return false
}

// SystemReleaseAsset describes a downloadable artifact attached to a GitHub
// release. CheckUpdate never downloads or executes these assets.
type SystemReleaseAsset struct {
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	ContentType        string `json:"content_type,omitempty"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

// SystemUpdateInfo contains release-page information only. UpdateAvailable is
// deliberately false for development/dirty builds and unparsable versions.
type SystemUpdateInfo struct {
	CurrentVersion  string               `json:"current_version"`
	LatestVersion   string               `json:"latest_version"`
	UpdateAvailable bool                 `json:"update_available"`
	HTMLURL         string               `json:"html_url"`
	Notes           string               `json:"notes"`
	PublishedAt     time.Time            `json:"published_at"`
	Assets          []SystemReleaseAsset `json:"assets"`
}

// CheckUpdate checks the fixed XLens latest-release endpoint. It has a hard
// ten-second timeout and a one-MiB response limit, and never self-updates.
func (s *SystemService) CheckUpdate(ctx context.Context) (*SystemUpdateInfo, error) {
	requestCtx, cancel := context.WithTimeout(ctx, systemUpdateTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, s.updateURL, nil)
	if err != nil {
		return nil, fmt.Errorf("create update request: %w", err)
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("User-Agent", "XLens-update-check")
	client := s.httpClient
	if client == nil {
		client = http.DefaultClient
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("check latest release: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("check latest release: unexpected HTTP status %s", response.Status)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, systemUpdateBodyLimit+1))
	if err != nil {
		return nil, fmt.Errorf("read latest release: %w", err)
	}
	if len(body) > systemUpdateBodyLimit {
		return nil, fmt.Errorf("latest release response exceeds %d bytes", systemUpdateBodyLimit)
	}
	var release struct {
		TagName     string `json:"tag_name"`
		HTMLURL     string `json:"html_url"`
		Body        string `json:"body"`
		PublishedAt string `json:"published_at"`
		Assets      []struct {
			Name               string `json:"name"`
			Size               int64  `json:"size"`
			ContentType        string `json:"content_type"`
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(body, &release); err != nil {
		return nil, fmt.Errorf("decode latest release: %w", err)
	}
	if strings.TrimSpace(release.TagName) == "" {
		return nil, fmt.Errorf("latest release has no tag_name")
	}
	publishedAt := time.Time{}
	if release.PublishedAt != "" {
		publishedAt, err = time.Parse(time.RFC3339, release.PublishedAt)
		if err != nil {
			return nil, fmt.Errorf("decode latest release published_at: %w", err)
		}
	}
	info := &SystemUpdateInfo{
		CurrentVersion: s.version,
		LatestVersion:  release.TagName,
		HTMLURL:        release.HTMLURL,
		Notes:          release.Body,
		PublishedAt:    publishedAt,
		Assets:         make([]SystemReleaseAsset, 0, len(release.Assets)),
	}
	for _, asset := range release.Assets {
		info.Assets = append(info.Assets, SystemReleaseAsset{
			Name:               asset.Name,
			Size:               asset.Size,
			ContentType:        asset.ContentType,
			BrowserDownloadURL: asset.BrowserDownloadURL,
		})
	}
	if comparison, ok := compareSystemVersions(s.version, release.TagName); ok && !s.systemDevelopmentBuild() {
		info.UpdateAvailable = comparison < 0
	}
	return info, nil
}

// compareSystemVersions returns -1, 0 or 1. Both values must be semantic
// versions (an optional leading v is accepted); build metadata is ignored by
// semver comparison as required by the specification.
func compareSystemVersions(left, right string) (int, bool) {
	left = normalizeSystemSemver(left)
	right = normalizeSystemSemver(right)
	if !semver.IsValid(left) || !semver.IsValid(right) {
		return 0, false
	}
	return semver.Compare(left, right), true
}

func normalizeSystemSemver(version string) string {
	version = strings.TrimSpace(version)
	if version == "" {
		return ""
	}
	if version[0] != 'v' && version[0] != 'V' {
		version = "v" + version
	} else if version[0] == 'V' {
		version = "v" + version[1:]
	}
	return version
}

func (s *SystemService) systemDevelopmentBuild() bool {
	version := strings.ToLower(strings.TrimSpace(s.version))
	if version == "" || version == "dev" || version == "development" || version == "(devel)" {
		return true
	}
	if strings.Contains(version, "dirty") || strings.Contains(version, "-dev") || strings.HasPrefix(version, "dev-") {
		return true
	}
	_, _, dirty := systemBuildInfo()
	return dirty
}
