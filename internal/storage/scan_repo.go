package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

// ScanRepo persists scans and their stages.
type ScanRepo struct {
	db *pgxpool.Pool
}

func NewScanRepo(db *pgxpool.Pool) *ScanRepo { return &ScanRepo{db: db} }

func rawJSON(b json.RawMessage) []byte {
	if len(b) == 0 {
		return []byte("{}")
	}
	return b
}

func (r *ScanRepo) CreateScan(ctx context.Context, s *model.Scan) error {
	progress := mustJSON(s.Progress)
	_, err := r.db.Exec(ctx, `
INSERT INTO scan (id, project_id, target_set_id, pipeline, policy_snapshot, status, progress, error, created_at, started_at, finished_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
		s.ID, s.ProjectID, s.TargetSetID, s.Pipeline, rawJSON(s.Policy), string(s.Status),
		progress, s.Error, s.CreatedAt, s.StartedAt, s.FinishedAt)
	return err
}

const scanSelect = `SELECT id, project_id, target_set_id, pipeline, policy_snapshot, status, progress, error, created_at, started_at, finished_at FROM scan`

func scanScan(row pgx.CollectableRow) (*model.Scan, error) {
	var s model.Scan
	var policyRaw, progressRaw []byte
	var status string
	if err := row.Scan(&s.ID, &s.ProjectID, &s.TargetSetID, &s.Pipeline, &policyRaw, &status,
		&progressRaw, &s.Error, &s.CreatedAt, &s.StartedAt, &s.FinishedAt); err != nil {
		return nil, err
	}
	s.Status = model.ScanStatus(status)
	s.Policy = json.RawMessage(policyRaw)
	if err := json.Unmarshal(progressRaw, &s.Progress); err != nil {
		return nil, fmt.Errorf("decode scan progress: %w", err)
	}
	return &s, nil
}

func (r *ScanRepo) GetScan(ctx context.Context, id string) (*model.Scan, error) {
	rows, err := r.db.Query(ctx, scanSelect+" WHERE id = $1", id)
	if err != nil {
		return nil, err
	}
	s, err := pgx.CollectOneRow(rows, scanScan)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, model.ErrNotFound
		}
		return nil, err
	}
	return s, nil
}

func (r *ScanRepo) ListScans(ctx context.Context, q model.ScanQuery) ([]*model.Scan, error) {
	var where []string
	var args []any
	add := func(clause string, vals ...any) {
		args = append(args, vals...)
		where = append(where, fmt.Sprintf(clause, placeholders(len(args)-len(vals)+1, len(vals))...))
	}
	if q.ProjectID != "" {
		add("project_id = %s", q.ProjectID)
	}
	if len(q.Statuses) > 0 {
		statuses := make([]string, len(q.Statuses))
		for i, s := range q.Statuses {
			statuses[i] = string(s)
		}
		add("status = ANY(%s)", statuses)
	}
	sqlStr := scanSelect
	if len(where) > 0 {
		sqlStr += " WHERE " + strings.Join(where, " AND ")
	}
	sqlStr += " ORDER BY created_at DESC"
	if q.Limit > 0 {
		args = append(args, q.Limit)
		sqlStr += fmt.Sprintf(" LIMIT $%d", len(args))
	}
	if q.Offset > 0 {
		args = append(args, q.Offset)
		sqlStr += fmt.Sprintf(" OFFSET $%d", len(args))
	}
	rows, err := r.db.Query(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanScan)
}

func (r *ScanRepo) ListActiveScans(ctx context.Context) ([]*model.Scan, error) {
	rows, err := r.db.Query(ctx, scanSelect+" WHERE status IN ('pending','running','pausing','cancelling') ORDER BY created_at")
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanScan)
}

func (r *ScanRepo) UpdateScanStatus(ctx context.Context, id string, status model.ScanStatus, errMsg string) error {
	var tag pgconn.CommandTag
	var err error
	switch {
	case status == model.ScanRunning:
		tag, err = r.db.Exec(ctx, `
UPDATE scan SET status = $2, error = $3, started_at = COALESCE(started_at, $4) WHERE id = $1`,
			id, string(status), errMsg, time.Now())
	case status.Terminal():
		tag, err = r.db.Exec(ctx, `
UPDATE scan SET status = $2, error = $3, finished_at = $4 WHERE id = $1`,
			id, string(status), errMsg, time.Now())
	default:
		tag, err = r.db.Exec(ctx, `UPDATE scan SET status = $2, error = $3 WHERE id = $1`,
			id, string(status), errMsg)
	}
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return model.ErrNotFound
	}
	return nil
}

func (r *ScanRepo) UpdateScanProgress(ctx context.Context, id string, p model.ScanProgress) error {
	tag, err := r.db.Exec(ctx, `UPDATE scan SET progress = $2 WHERE id = $1`, id, mustJSON(p))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return model.ErrNotFound
	}
	return nil
}

// ---------------------------------------------------------------------------
// Stages
// ---------------------------------------------------------------------------

func (r *ScanRepo) CreateStage(ctx context.Context, st *model.Stage) error {
	deps := st.Deps
	if deps == nil {
		deps = []string{}
	}
	inputs := st.Inputs
	if inputs == nil {
		inputs = []model.StageInput{}
	}
	_, err := r.db.Exec(ctx, `
INSERT INTO scan_stage (id, scan_id, name, capability, status, round, deps, inputs, feedback, optional, batch, policy_snapshot,
    total_jobs, done_jobs, failed_jobs, findings, budget_used, error, created_at, started_at, finished_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21)`,
		st.ID, st.ScanID, st.Name, st.Capability, string(st.Status), st.Round, mustJSON(deps), mustJSON(inputs),
		stageFeedbackJSON(st.Feedback), st.Optional, st.Batch, rawJSON(st.Policy), st.TotalJobs, st.DoneJobs, st.FailedJobs,
		st.Findings, st.BudgetUsed, st.Error, st.CreatedAt, st.StartedAt, st.FinishedAt)
	return err
}

func stageFeedbackJSON(fb *model.StageFeedback) []byte {
	if fb == nil || !fb.Enabled {
		return []byte("null")
	}
	b, err := json.Marshal(fb)
	if err != nil {
		return []byte("null")
	}
	return b
}

const stageSelect = `SELECT id, scan_id, name, capability, status, round, deps, inputs, feedback, optional, batch, policy_snapshot,
    total_jobs, done_jobs, failed_jobs, findings, budget_used, error, created_at, started_at, finished_at FROM scan_stage`

func scanStage(row pgx.CollectableRow) (*model.Stage, error) {
	var st model.Stage
	var status string
	var depsRaw, inputsRaw, feedbackRaw, policyRaw []byte
	if err := row.Scan(&st.ID, &st.ScanID, &st.Name, &st.Capability, &status, &st.Round, &depsRaw, &inputsRaw, &feedbackRaw,
		&st.Optional, &st.Batch, &policyRaw, &st.TotalJobs, &st.DoneJobs, &st.FailedJobs,
		&st.Findings, &st.BudgetUsed, &st.Error, &st.CreatedAt, &st.StartedAt, &st.FinishedAt); err != nil {
		return nil, err
	}
	st.Status = model.StageStatus(status)
	st.Deps = stringSlice(depsRaw)
	if len(inputsRaw) > 0 {
		_ = json.Unmarshal(inputsRaw, &st.Inputs)
	}
	if len(feedbackRaw) > 0 && string(feedbackRaw) != "null" {
		_ = json.Unmarshal(feedbackRaw, &st.Feedback)
	}
	st.Policy = json.RawMessage(policyRaw)
	return &st, nil
}

func (r *ScanRepo) GetStage(ctx context.Context, id string) (*model.Stage, error) {
	rows, err := r.db.Query(ctx, stageSelect+" WHERE id = $1", id)
	if err != nil {
		return nil, err
	}
	st, err := pgx.CollectOneRow(rows, scanStage)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, model.ErrNotFound
		}
		return nil, err
	}
	return st, nil
}

func (r *ScanRepo) ListStages(ctx context.Context, scanID string) ([]*model.Stage, error) {
	rows, err := r.db.Query(ctx, stageSelect+" WHERE scan_id = $1 ORDER BY created_at", scanID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanStage)
}

func (r *ScanRepo) UpdateStageStatus(ctx context.Context, id string, status model.StageStatus, errMsg string) error {
	var tag pgconn.CommandTag
	var err error
	switch {
	case status == model.StageRunning:
		tag, err = r.db.Exec(ctx, `
UPDATE scan_stage SET status = $2, error = $3, started_at = COALESCE(started_at, $4) WHERE id = $1`,
			id, string(status), errMsg, time.Now())
	case status.Terminal():
		tag, err = r.db.Exec(ctx, `
UPDATE scan_stage SET status = $2, error = $3, finished_at = $4 WHERE id = $1`,
			id, string(status), errMsg, time.Now())
	default:
		tag, err = r.db.Exec(ctx, `UPDATE scan_stage SET status = $2, error = $3 WHERE id = $1`,
			id, string(status), errMsg)
	}
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return model.ErrNotFound
	}
	return nil
}

func (r *ScanRepo) UpdateStageProgress(ctx context.Context, id string, total, done, failed, findings int) error {
	tag, err := r.db.Exec(ctx, `
UPDATE scan_stage SET total_jobs = $2, done_jobs = $3, failed_jobs = $4, findings = $5 WHERE id = $1`,
		id, total, done, failed, findings)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return model.ErrNotFound
	}
	return nil
}

func (r *ScanRepo) UpdateStageFeedback(ctx context.Context, id string, round, budgetUsed int) error {
	tag, err := r.db.Exec(ctx, `
UPDATE scan_stage SET round = $2, budget_used = $3 WHERE id = $1`, id, round, budgetUsed)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return model.ErrNotFound
	}
	return nil
}
