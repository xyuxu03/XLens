package platform

import (
	"context"
	"database/sql"
	"fmt"
	"runtime"
	"runtime/debug"
	"strconv"
	"time"
)

// SystemService provides process, database, and health information.
// dbPath and dataDir are local paths; version is the application build stamp.
type SystemService struct {
	db             *sql.DB
	dbPath         string
	dataDir        string
	version        string
	startedAt      time.Time
	vulnConfigured bool
}

// NewSystemService builds the system operations service.
func NewSystemService(db *sql.DB, dbPath, dataDir, version string) *SystemService {
	return &SystemService{
		db:        db,
		dbPath:    dbPath,
		dataDir:   dataDir,
		version:   version,
		startedAt: time.Now(),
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

// SystemDBHealth reports an actual database ping and its wall-clock latency.
type SystemDBHealth struct {
	OK        bool    `json:"ok"`
	LatencyMS float64 `json:"latency_ms"`
}

// SystemScanHealth reports scans which can still make progress.
type SystemScanHealth struct {
	Active int `json:"active"`
}

// SystemJobHealth reports current durable queue activity and retained terminal
// failures. Failed is historical (failed + dead), not work still in the queue.
type SystemJobHealth struct {
	Queued  int `json:"queued"`
	Running int `json:"running"` // leased + running
	Failed  int `json:"failed"`  // failed + dead, across retained job history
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
  COALESCE(SUM(CASE WHEN status IN ('leased', 'running') THEN 1 ELSE 0 END), 0),
  COALESCE(SUM(CASE WHEN status IN ('failed', 'dead') THEN 1 ELSE 0 END), 0)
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
	Version       string `json:"version"`
	GoVersion     string `json:"go_version"`
	GOOS          string `json:"goos"`
	GOARCH        string `json:"goarch"`
	BuildRevision string `json:"build_revision,omitempty"`
	BuildTime     string `json:"build_time,omitempty"`
	BuildDirty    bool   `json:"build_dirty"`
	SchemaVersion int64  `json:"schema_version"`
}

// Version returns build metadata from runtime/debug and the live goose schema
// version.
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
		Version:       s.version,
		GoVersion:     runtime.Version(),
		GOOS:          runtime.GOOS,
		GOARCH:        runtime.GOARCH,
		BuildRevision: revision,
		BuildTime:     buildTime,
		BuildDirty:    dirty,
		SchemaVersion: schemaVersion,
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

func systemGooseSchemaVersion(ctx context.Context, db *sql.DB) (int64, error) {
	var version int64
	if err := db.QueryRowContext(ctx, `
SELECT COALESCE(MAX(version_id), 0) FROM goose_db_version WHERE is_applied = TRUE`).Scan(&version); err != nil {
		return 0, err
	}
	return version, nil
}
