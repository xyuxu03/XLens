// Package monitor implements scheduled GitHub/CVE intelligence monitors:
// cron-driven searches that persist only new results and keep a run history.
package monitor

import (
	"context"
	"time"
)

type Kind string

const (
	KindGitHub Kind = "github"
	KindCVE    Kind = "cve"
)

func (k Kind) Valid() bool { return k == KindGitHub || k == KindCVE }

// Monitor is one scheduled search.
type Monitor struct {
	ID        string     `json:"id"`
	Seq       int        `json:"seq"`
	Name      string     `json:"name"`
	Kind      Kind       `json:"kind"`
	Query     string     `json:"query"`
	Cron      string     `json:"cron"`
	Enabled   bool       `json:"enabled"`
	RunCount  int        `json:"run_count"`
	LastRunAt *time.Time `json:"last_run_at,omitempty"`
	NextRunAt *time.Time `json:"next_run_at,omitempty"`
	LastError string     `json:"last_error,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// Item is one normalized search hit before persistence.
type Item struct {
	Fingerprint string
	Title       string
	URL         string
	Severity    string
	Description string
}

// Result is a persisted, deduplicated hit. FirstSeen/LastSeen let the console
// distinguish new findings from still-present ones.
type Result struct {
	ID          string    `json:"id"`
	MonitorID   string    `json:"monitor_id"`
	Kind        Kind      `json:"kind"`
	Fingerprint string    `json:"fingerprint"`
	Title       string    `json:"title"`
	URL         string    `json:"url"`
	Severity    string    `json:"severity,omitempty"`
	Description string    `json:"description,omitempty"`
	FirstSeen   time.Time `json:"first_seen"`
	LastSeen    time.Time `json:"last_seen"`
}

// Run is one execution of a monitor.
type Run struct {
	ID         string     `json:"id"`
	MonitorID  string     `json:"monitor_id"`
	Status     string     `json:"status"` // running | completed | failed
	Total      int        `json:"total"`
	NewCount   int        `json:"new_count"`
	Error      string     `json:"error,omitempty"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

// Store persists monitors, results and runs.
type Store interface {
	CreateMonitor(ctx context.Context, m *Monitor) error
	GetMonitor(ctx context.Context, id string) (*Monitor, error)
	ListMonitors(ctx context.Context) ([]*Monitor, error)
	ListDueMonitors(ctx context.Context, now time.Time) ([]*Monitor, error)
	UpdateMonitor(ctx context.Context, m *Monitor) error
	DeleteMonitor(ctx context.Context, id string) error

	CreateMonitorRun(ctx context.Context, r *Run) error
	UpdateMonitorRun(ctx context.Context, r *Run) error
	ListMonitorRuns(ctx context.Context, monitorID string, limit int) ([]*Run, error)

	// UpsertResults inserts new fingerprints and bumps last_seen on existing
	// ones, returning how many rows were newly inserted.
	UpsertResults(ctx context.Context, monitorID string, kind Kind, items []Item, now time.Time) (int, error)
	ListResults(ctx context.Context, monitorID string, limit int) ([]*Result, error)
	// ListResultsSince returns results first seen at or after since (used to
	// build the new-findings notification).
	ListResultsSince(ctx context.Context, monitorID string, since time.Time) ([]*Result, error)
}
