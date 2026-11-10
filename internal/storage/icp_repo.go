package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"github.com/xyuxu/xlens/internal/enrich/icp"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

// ICPRepo persists asynchronous MIIT ICP lookup tasks and their result set.
type ICPRepo struct {
	db *sql.DB
}

func NewICPRepo(db *sql.DB) *ICPRepo { return &ICPRepo{db: db} }

func (r *ICPRepo) CreateICPTask(ctx context.Context, t *icp.Task) error {
	if t.CreatedAt.IsZero() {
		t.CreatedAt = time.Now().UTC()
	}
	if t.QueryType == "" {
		t.QueryType = "web"
	}
	res, err := r.db.ExecContext(ctx, `
INSERT INTO icp_task (id, seq, project_id, name, query, query_type, status, total, record_count, pages, max_pages, error, records_json, created_at, started_at, finished_at)
SELECT ?, COALESCE(MAX(seq), 0) + 1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ? FROM icp_task`,
		t.ID, t.ProjectID, t.Name, t.Query, t.QueryType, string(t.Status), t.Total, t.RecordCount, t.Pages, t.MaxPages, t.Error,
		marshalRecords(t.Records), formatTime(t.CreatedAt), nullableTime(t.StartedAt), nullableTime(t.FinishedAt))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrConflict
	}
	_ = r.db.QueryRowContext(ctx, `SELECT seq FROM icp_task WHERE id = ?`, t.ID).Scan(&t.Seq)
	return nil
}

const icpTaskColumns = `id, seq, project_id, name, query, query_type, status, total, record_count, pages, max_pages, error, created_at, started_at, finished_at`
const icpTaskSelect = `SELECT ` + icpTaskColumns + ` FROM icp_task`
const icpTaskSelectWithRecords = `SELECT ` + icpTaskColumns + `, records_json FROM icp_task`

func scanICPTask(row *sql.Rows, withRecords bool) (*icp.Task, error) {
	var t icp.Task
	var status string
	var createdRaw []byte
	var started, finished sql.NullString
	var recordsRaw []byte
	dest := []any{&t.ID, &t.Seq, &t.ProjectID, &t.Name, &t.Query, &t.QueryType, &status, &t.Total,
		&t.RecordCount, &t.Pages, &t.MaxPages, &t.Error, &createdRaw, &started, &finished}
	if withRecords {
		dest = append(dest, &recordsRaw)
	}
	if err := row.Scan(dest...); err != nil {
		return nil, err
	}
	t.Status = icp.TaskStatus(status)
	t.CreatedAt = parseTime(createdRaw)
	t.StartedAt = scanTimePtr(started)
	t.FinishedAt = scanTimePtr(finished)
	if withRecords && len(recordsRaw) > 0 {
		_ = json.Unmarshal(recordsRaw, &t.Records)
	}
	return &t, nil
}

func (r *ICPRepo) GetICPTask(ctx context.Context, id string) (*icp.Task, error) {
	rows, err := r.db.QueryContext(ctx, icpTaskSelectWithRecords+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	tasks, err := collect(rows, func(row *sql.Rows) (*icp.Task, error) { return scanICPTask(row, true) })
	if err != nil {
		return nil, err
	}
	if len(tasks) == 0 {
		return nil, model.ErrNotFound
	}
	return tasks[0], nil
}

func (r *ICPRepo) GetICPTaskBySeq(ctx context.Context, seq int) (*icp.Task, error) {
	rows, err := r.db.QueryContext(ctx, icpTaskSelectWithRecords+" WHERE seq = ?", seq)
	if err != nil {
		return nil, err
	}
	tasks, err := collect(rows, func(row *sql.Rows) (*icp.Task, error) { return scanICPTask(row, true) })
	if err != nil {
		return nil, err
	}
	if len(tasks) == 0 {
		return nil, model.ErrNotFound
	}
	return tasks[0], nil
}

func (r *ICPRepo) taskWhere(q icp.TaskQuery) (string, []any) {
	var parts []string
	args := []any{}
	if q.ProjectID != "" {
		parts = append(parts, "project_id = ?")
		args = append(args, q.ProjectID)
	}
	if q.Status != "" {
		parts = append(parts, "status = ?")
		args = append(args, q.Status)
	}
	if q.Query != "" {
		parts = append(parts, "(query LIKE ? OR name LIKE ?)")
		like := "%" + q.Query + "%"
		args = append(args, like, like)
	}
	if len(parts) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(parts, " AND "), args
}

func (r *ICPRepo) ListICPTasks(ctx context.Context, q icp.TaskQuery) ([]*icp.Task, error) {
	if q.Limit <= 0 || q.Limit > 1000 {
		q.Limit = 100
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	where, args := r.taskWhere(q)
	query := icpTaskSelect + where + " ORDER BY seq DESC LIMIT ? OFFSET ?"
	args = append(args, q.Limit, q.Offset)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	return collect(rows, func(row *sql.Rows) (*icp.Task, error) { return scanICPTask(row, false) })
}

func (r *ICPRepo) CountICPTasks(ctx context.Context, q icp.TaskQuery) (int, error) {
	where, args := r.taskWhere(q)
	var n int
	err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM icp_task"+where, args...).Scan(&n)
	return n, err
}

func (r *ICPRepo) UpdateICPTask(ctx context.Context, t *icp.Task) error {
	res, err := r.db.ExecContext(ctx, `
UPDATE icp_task SET status = ?, total = ?, record_count = ?, pages = ?, max_pages = ?, error = ?, records_json = ?,
  started_at = ?, finished_at = ?
WHERE id = ?`,
		string(t.Status), t.Total, t.RecordCount, t.Pages, t.MaxPages, t.Error, marshalRecords(t.Records),
		nullableTime(t.StartedAt), nullableTime(t.FinishedAt), t.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrNotFound
	}
	return nil
}

func (r *ICPRepo) DeleteICPTask(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM icp_task WHERE id = ?`, id)
	return err
}

func marshalRecords(records []icp.Record) []byte {
	if records == nil {
		return []byte("[]")
	}
	b, err := json.Marshal(records)
	if err != nil {
		return []byte("[]")
	}
	return b
}
