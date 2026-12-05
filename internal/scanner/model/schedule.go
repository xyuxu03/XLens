package model

import (
	"context"
	"time"
)

// Schedule is a periodic scan definition (ADR M11): a project + scan spec
// (discovery strategy OR pipeline name) + targets + cron expression, fired by
// the schedule runner into a normal scan (full scope/egress enforcement).
type Schedule struct {
	ID        string   `json:"id"`
	Seq       int      `json:"seq"`
	Name      string   `json:"name"`
	ProjectID string   `json:"project_id"`
	Strategy  string   `json:"strategy,omitempty"` // discovery strategy
	Pipeline  string   `json:"pipeline,omitempty"` // built-in pipeline template (custom pipelines were removed)
	Preset    string   `json:"preset"`
	Targets   []string `json:"targets"`
	// Kind is cron (recurring), once (one future run) or monitor (recurring
	// asset monitor with its own management row).
	Kind      string     `json:"kind"`
	Cron      string     `json:"cron,omitempty"`
	RunAt     *time.Time `json:"run_at,omitempty"`
	Enabled   bool       `json:"enabled"`
	CreatedBy string     `json:"created_by,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`

	// Run state.
	LastRunAt  *time.Time `json:"last_run_at,omitempty"`
	NextRunAt  *time.Time `json:"next_run_at,omitempty"`
	LastScanID string     `json:"last_scan_id,omitempty"`
	RunCount   int        `json:"run_count"`
	LastError  string     `json:"last_error,omitempty"`
}

// ScheduleStore persists schedules. Separate from Store; the concrete
// PostgreSQL store implements it.
type ScheduleStore interface {
	CreateSchedule(ctx context.Context, s *Schedule) error
	GetSchedule(ctx context.Context, id string) (*Schedule, error)
	GetScheduleBySeq(ctx context.Context, seq int) (*Schedule, error)
	ListSchedules(ctx context.Context, projectID string) ([]*Schedule, error)
	// ListDueSchedules returns enabled schedules whose next_run_at <= now.
	ListDueSchedules(ctx context.Context, now time.Time) ([]*Schedule, error)
	// ListIncompleteSchedules returns schedules whose last fire claimed a
	// run (run_count advanced, next_run_at moved) but never completed
	// (last_scan_id is empty). The runner recovers these on startup so a
	// crash between ClaimScheduleRun and CompleteScheduleRun does not
	// permanently lose the fired run.
	ListIncompleteSchedules(ctx context.Context) ([]*Schedule, error)
	UpdateSchedule(ctx context.Context, s *Schedule) error
	// RecordRun stamps last/next run, scan id, run count and last error.
	RecordRun(ctx context.Context, id string, lastRun time.Time, nextRun *time.Time, scanID, errMsg string) error
	SetScheduleEnabled(ctx context.Context, id string, enabled bool, nextRun *time.Time) error
	DeleteSchedule(ctx context.Context, id string) error
}
