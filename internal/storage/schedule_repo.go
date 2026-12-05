package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

// ErrScheduleNotFound is returned when a schedule does not exist.
var ErrScheduleNotFound = errors.New("schedule not found")

// ScheduleRepo persists periodic scan schedules in PostgreSQL.
type ScheduleRepo struct {
	db *sql.DB
}

func NewScheduleRepo(db *sql.DB) *ScheduleRepo { return &ScheduleRepo{db: db} }

const scheduleSelect = `SELECT id, seq, name, project_id, strategy, pipeline, preset, targets, kind, run_at, cron, enabled,
    created_by, created_at, updated_at, last_run_at, next_run_at, last_scan_id, run_count, last_error FROM scan_schedule`

func scanSchedule(row *sql.Rows) (*model.Schedule, error) {
	var s model.Schedule
	var targetsRaw, createdRaw, updatedRaw []byte
	var runAt, lastRun, nextRun sql.NullString
	if err := row.Scan(&s.ID, &s.Seq, &s.Name, &s.ProjectID, &s.Strategy, &s.Pipeline, &s.Preset, &targetsRaw,
		&s.Kind, &runAt, &s.Cron, &s.Enabled, &s.CreatedBy, &createdRaw, &updatedRaw, &lastRun, &nextRun, &s.LastScanID,
		&s.RunCount, &s.LastError); err != nil {
		return nil, err
	}
	if len(targetsRaw) > 0 {
		_ = json.Unmarshal(targetsRaw, &s.Targets)
	}
	s.CreatedAt = parseTime(createdRaw)
	s.UpdatedAt = parseTime(updatedRaw)
	s.RunAt = scanTimePtr(runAt)
	s.LastRunAt = scanTimePtr(lastRun)
	s.NextRunAt = scanTimePtr(nextRun)
	return &s, nil
}

func (r *ScheduleRepo) CreateSchedule(ctx context.Context, s *model.Schedule) error {
	targets, _ := json.Marshal(s.Targets)
	_, err := r.db.ExecContext(ctx, `
INSERT INTO scan_schedule (id, seq, name, project_id, strategy, pipeline, preset, targets, kind, run_at, cron, enabled,
    created_by, created_at, updated_at, last_run_at, next_run_at, last_scan_id, run_count, last_error)
VALUES ($1, nextval('scan_schedule_seq_num'), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19)`,
		s.ID, s.Name, s.ProjectID, s.Strategy, s.Pipeline, s.Preset, string(targets), s.Kind, nullableTime(s.RunAt), s.Cron, s.Enabled,
		s.CreatedBy, formatTime(s.CreatedAt), formatTime(s.UpdatedAt),
		nullableTime(s.LastRunAt), nullableTime(s.NextRunAt), s.LastScanID, s.RunCount, s.LastError)
	if err != nil {
		return err
	}
	return r.db.QueryRowContext(ctx, `SELECT seq FROM scan_schedule WHERE id = $1`, s.ID).Scan(&s.Seq)
}

func (r *ScheduleRepo) GetSchedule(ctx context.Context, id string) (*model.Schedule, error) {
	rows, err := r.db.QueryContext(ctx, scheduleSelect+` WHERE id = $1`, id)
	if err != nil {
		return nil, err
	}
	return collectOne(rows, scanSchedule, ErrScheduleNotFound)
}

func (r *ScheduleRepo) GetScheduleBySeq(ctx context.Context, seq int) (*model.Schedule, error) {
	rows, err := r.db.QueryContext(ctx, scheduleSelect+` WHERE seq = $1`, seq)
	if err != nil {
		return nil, err
	}
	return collectOne(rows, scanSchedule, ErrScheduleNotFound)
}

func (r *ScheduleRepo) ListSchedules(ctx context.Context, projectID string) ([]*model.Schedule, error) {
	q := scheduleSelect
	args := []any{}
	if projectID != "" {
		q += ` WHERE project_id = $1`
		args = append(args, projectID)
	}
	q += ` ORDER BY seq`
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanSchedule)
}

func (r *ScheduleRepo) ListDueSchedules(ctx context.Context, now time.Time) ([]*model.Schedule, error) {
	rows, err := r.db.QueryContext(ctx, scheduleSelect+` WHERE enabled = TRUE AND next_run_at IS NOT NULL AND next_run_at <= $1 ORDER BY next_run_at`, formatTime(now))
	if err != nil {
		return nil, err
	}
	return collect(rows, scanSchedule)
}

// ListIncompleteSchedules returns schedules whose last fire claimed a run
// (run_count advanced) but never completed (last_scan_id is empty). The
// runner recovers these on startup so a crash between ClaimScheduleRun and
// CompleteScheduleRun does not permanently lose the fired run.
func (r *ScheduleRepo) ListIncompleteSchedules(ctx context.Context) ([]*model.Schedule, error) {
	rows, err := r.db.QueryContext(ctx, scheduleSelect+` WHERE run_count > 0 AND (last_scan_id IS NULL OR last_scan_id = '') ORDER BY last_run_at`)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanSchedule)
}

func (r *ScheduleRepo) UpdateSchedule(ctx context.Context, s *model.Schedule) error {
	targets, _ := json.Marshal(s.Targets)
	res, err := r.db.ExecContext(ctx, `
UPDATE scan_schedule SET name = $1, project_id = $2, strategy = $3, pipeline = $4, preset = $5, targets = $6,
    kind = $7, run_at = $8, cron = $9, enabled = $10, updated_at = $11, next_run_at = $12
WHERE id = $13`,
		s.Name, s.ProjectID, s.Strategy, s.Pipeline, s.Preset, string(targets), s.Kind, nullableTime(s.RunAt), s.Cron, s.Enabled,
		formatTime(s.UpdatedAt), nullableTime(s.NextRunAt), s.ID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrScheduleNotFound
	}
	return nil
}

func (r *ScheduleRepo) RecordRun(ctx context.Context, id string, lastRun time.Time, nextRun *time.Time, scanID, errMsg string) error {
	_, err := r.db.ExecContext(ctx, `
UPDATE scan_schedule SET last_run_at = $1, next_run_at = $2, last_scan_id = $3, last_error = $4,
    enabled = CASE WHEN kind = 'once' THEN FALSE ELSE enabled END,
    run_count = run_count + 1, updated_at = $5 WHERE id = $6`,
		formatTime(lastRun), nullableTime(nextRun), scanID, errMsg, formatTime(nowUTC()), id)
	return err
}

// ClaimScheduleRun atomically claims exactly one fire generation before a scan
// is created. The expected next-run timestamp and run count form the CAS
// version, so concurrent runners cannot both create a scan for the same fire.
func (r *ScheduleRepo) ClaimScheduleRun(ctx context.Context, id string, expectedRunCount int, expectedNext *time.Time, lastRun time.Time, nextRun *time.Time) (bool, error) {
	res, err := r.db.ExecContext(ctx, `
UPDATE scan_schedule SET last_run_at = $1, next_run_at = $2, last_scan_id = '', last_error = '',
    enabled = CASE WHEN kind = 'once' THEN FALSE ELSE enabled END,
    run_count = run_count + 1, updated_at = $3
WHERE id = $4 AND run_count = $5 AND next_run_at IS NOT DISTINCT FROM $6`,
		formatTime(lastRun), nullableTime(nextRun), formatTime(nowUTC()), id, expectedRunCount, nullableTime(expectedNext))
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// CompleteScheduleRun attaches the outcome only to the claimed generation.
func (r *ScheduleRepo) CompleteScheduleRun(ctx context.Context, id string, runCount int, scanID, errMsg string) (bool, error) {
	res, err := r.db.ExecContext(ctx, `
UPDATE scan_schedule SET last_scan_id = $1, last_error = $2, updated_at = $3
WHERE id = $4 AND run_count = $5`,
		scanID, errMsg, formatTime(nowUTC()), id, runCount)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

func (r *ScheduleRepo) SetScheduleEnabled(ctx context.Context, id string, enabled bool, nextRun *time.Time) error {
	res, err := r.db.ExecContext(ctx, `UPDATE scan_schedule SET enabled = $1, next_run_at = $2, updated_at = $3 WHERE id = $4`,
		enabled, nullableTime(nextRun), formatTime(nowUTC()), id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrScheduleNotFound
	}
	return nil
}

func (r *ScheduleRepo) DeleteSchedule(ctx context.Context, id string) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM scan_schedule WHERE id = $1`, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrScheduleNotFound
	}
	return nil
}
