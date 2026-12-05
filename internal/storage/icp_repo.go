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
VALUES ($1, nextval('icp_task_seq_num'), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)`,
		t.ID, t.ProjectID, t.Name, t.Query, t.QueryType, string(t.Status), t.Total, t.RecordCount, t.Pages, t.MaxPages, t.Error,
		marshalRecords(t.Records), formatTime(t.CreatedAt), nullableTime(t.StartedAt), nullableTime(t.FinishedAt))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrConflict
	}
	_ = r.db.QueryRowContext(ctx, `SELECT seq FROM icp_task WHERE id = $1`, t.ID).Scan(&t.Seq)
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
	rows, err := r.db.QueryContext(ctx, icpTaskSelectWithRecords+" WHERE id = $1", id)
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
	rows, err := r.db.QueryContext(ctx, icpTaskSelectWithRecords+" WHERE seq = $1", seq)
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
	arg := func(v any) string {
		args = append(args, v)
		return "$" + itoa(len(args))
	}
	if q.ProjectID != "" {
		parts = append(parts, "project_id = "+arg(q.ProjectID))
	}
	if q.Status != "" {
		parts = append(parts, "status = "+arg(q.Status))
	}
	if q.Query != "" {
		like := "%" + q.Query + "%"
		parts = append(parts, "(query ILIKE "+arg(like)+" OR name ILIKE "+arg(like)+")")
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
	args = append(args, q.Limit, q.Offset)
	query := icpTaskSelect + where + " ORDER BY seq DESC LIMIT $" + itoa(len(args)-1) + " OFFSET $" + itoa(len(args))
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
UPDATE icp_task SET status = $1, total = $2, record_count = $3, pages = $4, max_pages = $5, error = $6, records_json = $7,
  started_at = $8, finished_at = $9
WHERE id = $10`,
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
	_, err := r.db.ExecContext(ctx, `DELETE FROM icp_task WHERE id = $1`, id)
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
