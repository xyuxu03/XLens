package storage

import (
	"context"
	"database/sql"
	"time"

	"github.com/xyuxu/xlens/internal/enrich/monitor"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

// IntelMonitorRepo persists scheduled GitHub/CVE monitors and their history.
type IntelMonitorRepo struct {
	db *sql.DB
}

func NewIntelMonitorRepo(db *sql.DB) *IntelMonitorRepo { return &IntelMonitorRepo{db: db} }

const intelMonitorColumns = `id, seq, name, kind, query, cron, enabled, run_count, last_run_at, next_run_at, last_error, created_at, updated_at`
const intelMonitorSelect = `SELECT ` + intelMonitorColumns + ` FROM intel_monitor`

func scanIntelMonitor(row *sql.Rows) (*monitor.Monitor, error) {
	var m monitor.Monitor
	var kind string
	var createdRaw, updatedRaw []byte
	var lastRun, nextRun sql.NullString
	if err := row.Scan(&m.ID, &m.Seq, &m.Name, &kind, &m.Query, &m.Cron, &m.Enabled, &m.RunCount,
		&lastRun, &nextRun, &m.LastError, &createdRaw, &updatedRaw); err != nil {
		return nil, err
	}
	m.Kind = monitor.Kind(kind)
	m.LastRunAt = scanTimePtr(lastRun)
	m.NextRunAt = scanTimePtr(nextRun)
	m.CreatedAt = parseTime(createdRaw)
	m.UpdatedAt = parseTime(updatedRaw)
	return &m, nil
}

func (r *IntelMonitorRepo) CreateMonitor(ctx context.Context, m *monitor.Monitor) error {
	res, err := r.db.ExecContext(ctx, `
INSERT INTO intel_monitor (id, seq, name, kind, query, cron, enabled, run_count, last_run_at, next_run_at, last_error, created_at, updated_at)
VALUES ($1, nextval('intel_monitor_seq_num'), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
		m.ID, m.Name, string(m.Kind), m.Query, m.Cron, m.Enabled, m.RunCount,
		nullableTime(m.LastRunAt), nullableTime(m.NextRunAt), m.LastError, formatTime(m.CreatedAt), formatTime(m.UpdatedAt))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrConflict
	}
	_ = r.db.QueryRowContext(ctx, `SELECT seq FROM intel_monitor WHERE id = $1`, m.ID).Scan(&m.Seq)
	return nil
}

func (r *IntelMonitorRepo) GetMonitor(ctx context.Context, id string) (*monitor.Monitor, error) {
	rows, err := r.db.QueryContext(ctx, intelMonitorSelect+" WHERE id = $1", id)
	if err != nil {
		return nil, err
	}
	items, err := collect(rows, scanIntelMonitor)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, model.ErrNotFound
	}
	return items[0], nil
}

func (r *IntelMonitorRepo) ListMonitors(ctx context.Context) ([]*monitor.Monitor, error) {
	rows, err := r.db.QueryContext(ctx, intelMonitorSelect+" ORDER BY seq DESC")
	if err != nil {
		return nil, err
	}
	return collect(rows, scanIntelMonitor)
}

func (r *IntelMonitorRepo) ListDueMonitors(ctx context.Context, now time.Time) ([]*monitor.Monitor, error) {
	rows, err := r.db.QueryContext(ctx, intelMonitorSelect+` WHERE enabled = TRUE AND (next_run_at IS NULL OR next_run_at <= $1) ORDER BY seq`, formatTime(now))
	if err != nil {
		return nil, err
	}
	return collect(rows, scanIntelMonitor)
}

func (r *IntelMonitorRepo) UpdateMonitor(ctx context.Context, m *monitor.Monitor) error {
	res, err := r.db.ExecContext(ctx, `
UPDATE intel_monitor SET name = $1, kind = $2, query = $3, cron = $4, enabled = $5, run_count = $6,
  last_run_at = $7, next_run_at = $8, last_error = $9, updated_at = $10 WHERE id = $11`,
		m.Name, string(m.Kind), m.Query, m.Cron, m.Enabled, m.RunCount,
		nullableTime(m.LastRunAt), nullableTime(m.NextRunAt), m.LastError, formatTime(m.UpdatedAt), m.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrNotFound
	}
	return nil
}

func (r *IntelMonitorRepo) DeleteMonitor(ctx context.Context, id string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, q := range []string{`DELETE FROM intel_result WHERE monitor_id = $1`, `DELETE FROM intel_run WHERE monitor_id = $1`, `DELETE FROM intel_monitor WHERE id = $1`} {
		if _, err := tx.ExecContext(ctx, q, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

const intelRunColumns = `id, monitor_id, status, total, new_count, error, started_at, finished_at`
const intelRunSelect = `SELECT ` + intelRunColumns + ` FROM intel_run`

func scanIntelRun(row *sql.Rows) (*monitor.Run, error) {
	var r monitor.Run
	var startedRaw []byte
	var finished sql.NullString
	if err := row.Scan(&r.ID, &r.MonitorID, &r.Status, &r.Total, &r.NewCount, &r.Error, &startedRaw, &finished); err != nil {
		return nil, err
	}
	r.StartedAt = parseTime(startedRaw)
	r.FinishedAt = scanTimePtr(finished)
	return &r, nil
}

func (r *IntelMonitorRepo) CreateMonitorRun(ctx context.Context, run *monitor.Run) error {
	_, err := r.db.ExecContext(ctx, `
INSERT INTO intel_run (id, monitor_id, status, total, new_count, error, started_at, finished_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		run.ID, run.MonitorID, run.Status, run.Total, run.NewCount, run.Error, formatTime(run.StartedAt), nullableTime(run.FinishedAt))
	return err
}

func (r *IntelMonitorRepo) UpdateMonitorRun(ctx context.Context, run *monitor.Run) error {
	_, err := r.db.ExecContext(ctx, `
UPDATE intel_run SET status = $1, total = $2, new_count = $3, error = $4, finished_at = $5 WHERE id = $6`,
		run.Status, run.Total, run.NewCount, run.Error, nullableTime(run.FinishedAt), run.ID)
	return err
}

func (r *IntelMonitorRepo) ListMonitorRuns(ctx context.Context, monitorID string, limit int) ([]*monitor.Run, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := r.db.QueryContext(ctx, intelRunSelect+` WHERE monitor_id = $1 ORDER BY started_at DESC LIMIT $2`, monitorID, limit)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanIntelRun)
}

func (r *IntelMonitorRepo) UpsertResults(ctx context.Context, monitorID string, kind monitor.Kind, items []monitor.Item, now time.Time) (int, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	added := 0
	for _, it := range items {
		res, err := tx.ExecContext(ctx, `
INSERT INTO intel_result (id, monitor_id, kind, fingerprint, title, url, severity, description, first_seen, last_seen)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
ON CONFLICT DO NOTHING`,
			"res_"+monitorID+"_"+it.Fingerprint, monitorID, string(kind), it.Fingerprint, it.Title, it.URL, it.Severity, it.Description,
			formatTime(now), formatTime(now))
		if err != nil {
			return 0, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			added++
		}
		if _, err := tx.ExecContext(ctx, `
UPDATE intel_result SET title = $1, url = $2, severity = $3, description = $4, last_seen = $5
WHERE monitor_id = $6 AND fingerprint = $7`, it.Title, it.URL, it.Severity, it.Description, formatTime(now), monitorID, it.Fingerprint); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return added, nil
}

const intelResultSelect = `SELECT id, monitor_id, kind, fingerprint, title, url, severity, description, first_seen, last_seen FROM intel_result`

func scanIntelResult(row *sql.Rows) (*monitor.Result, error) {
	var r monitor.Result
	var kind string
	var firstRaw, lastRaw []byte
	if err := row.Scan(&r.ID, &r.MonitorID, &kind, &r.Fingerprint, &r.Title, &r.URL, &r.Severity, &r.Description, &firstRaw, &lastRaw); err != nil {
		return nil, err
	}
	r.Kind = monitor.Kind(kind)
	r.FirstSeen = parseTime(firstRaw)
	r.LastSeen = parseTime(lastRaw)
	return &r, nil
}

func (r *IntelMonitorRepo) ListResultsSince(ctx context.Context, monitorID string, since time.Time) ([]*monitor.Result, error) {
	rows, err := r.db.QueryContext(ctx, intelResultSelect+` WHERE monitor_id = $1 AND first_seen >= $2 ORDER BY first_seen DESC LIMIT 100`, monitorID, formatTime(since))
	if err != nil {
		return nil, err
	}
	return collect(rows, scanIntelResult)
}

func (r *IntelMonitorRepo) ListResults(ctx context.Context, monitorID string, limit int) ([]*monitor.Result, error) {
	if limit <= 0 || limit > 2000 {
		limit = 500
	}
	rows, err := r.db.QueryContext(ctx, intelResultSelect+` WHERE monitor_id = $1 ORDER BY first_seen DESC LIMIT $2`, monitorID, limit)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanIntelResult)
}
