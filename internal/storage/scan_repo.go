package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

// ScanRepo persists scans and their stages.
type ScanRepo struct {
	db *sql.DB
}

func NewScanRepo(db *sql.DB) *ScanRepo { return &ScanRepo{db: db} }

// dbExec is satisfied by both *sql.DB and *sql.Conn, so the row-writing
// helpers can run either standalone or inside an immediateTx.
type dbExec interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func (r *ScanRepo) CreateScan(ctx context.Context, s *model.Scan) error {
	return createScan(ctx, r.db, s)
}

func createScan(ctx context.Context, q dbExec, s *model.Scan) error {
	if s.ExecutionMode == "" {
		s.ExecutionMode = model.ExecutionDAG
	}
	progress := mustJSON(s.Progress)
	stats := []byte("{}")
	// seq is assigned atomically from the table max (INSERT…SELECT on the
	// same table is single-statement-atomic under the SQLite single writer).
	res, err := q.ExecContext(ctx, `
INSERT INTO scan (id, seq, project_id, target_set_id, batch_id, schedule_id, pipeline, execution_mode, policy_snapshot, spec_snapshot, status, progress, stats, error, created_at, started_at, finished_at)
SELECT ?, COALESCE(MAX(seq), 0) + 1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ? FROM scan`,
		s.ID, s.ProjectID, s.TargetSetID, s.BatchID, s.ScheduleID, s.Pipeline, string(s.ExecutionMode), rawJSON(s.Policy), rawJSON(s.Spec), string(s.Status),
		progress, stats, s.Error, formatTime(s.CreatedAt), nullableTime(s.StartedAt), nullableTime(s.FinishedAt))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	// Read back the assigned seq for the caller/UI (single row).
	_ = q.QueryRowContext(ctx, `SELECT seq FROM scan WHERE id = ?`, s.ID).Scan(&s.Seq)
	return nil
}

// CreateScanAggregate creates the target set, the scan header and every stage
// in one transaction. Without it a mid-plan failure (e.g. the fifth stage
// insert) left an orphaned target set + scan + partial stages behind, and a
// user retry created a second copy.
func (r *ScanRepo) CreateScanAggregate(ctx context.Context, ts *model.TargetSet, targets []*model.Target, sc *model.Scan, stages []*model.Stage) error {
	err := immediateTx(ctx, r.db, func(conn *sql.Conn) error {
		if err := insertTargetSet(ctx, conn, ts, targets); err != nil {
			return err
		}
		if err := createScan(ctx, conn, sc); err != nil {
			return err
		}
		for _, st := range stages {
			if err := createStage(ctx, conn, st); err != nil {
				return err
			}
		}
		return nil
	})
	if isScheduleActiveViolation(err) {
		return model.ErrScheduleAlreadyRunning
	}
	return err
}

// isScheduleActiveViolation reports whether err is the partial-unique-index
// violation on scan(schedule_id) — the "one active scan per schedule" guard.
// The message check is driver-specific on purpose: the same error code also
// covers primary-key collisions on other tables, which must not be remapped.
func isScheduleActiveViolation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed: scan.schedule_id")
}

const scanSelect = `SELECT id, seq, project_id, target_set_id, batch_id, schedule_id, pipeline, execution_mode, policy_snapshot, spec_snapshot, status, progress, error, created_at, started_at, finished_at FROM scan`

func scanScan(row *sql.Rows) (*model.Scan, error) {
	var s model.Scan
	var policyRaw, specRaw, progressRaw, createdRaw []byte
	var started, finished sql.NullString
	if err := row.Scan(&s.ID, &s.Seq, &s.ProjectID, &s.TargetSetID, &s.BatchID, &s.ScheduleID, &s.Pipeline, &s.ExecutionMode, &policyRaw, &specRaw, &s.Status,
		&progressRaw, &s.Error, &createdRaw, &started, &finished); err != nil {
		return nil, err
	}
	s.Policy = json.RawMessage(policyRaw)
	if len(specRaw) > 0 {
		s.Spec = json.RawMessage(specRaw)
	}
	if err := json.Unmarshal(progressRaw, &s.Progress); err != nil {
		return nil, err
	}
	s.CreatedAt = parseTime(createdRaw)
	s.StartedAt = scanTimePtr(started)
	s.FinishedAt = scanTimePtr(finished)
	return &s, nil
}

func (r *ScanRepo) GetScan(ctx context.Context, id string) (*model.Scan, error) {
	rows, err := r.db.QueryContext(ctx, scanSelect+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	scans, err := collect(rows, scanScan)
	if err != nil {
		return nil, err
	}
	if len(scans) == 0 {
		return nil, model.ErrNotFound
	}
	return scans[0], nil
}

func (r *ScanRepo) GetScanBySeq(ctx context.Context, seq int) (*model.Scan, error) {
	rows, err := r.db.QueryContext(ctx, scanSelect+" WHERE seq = ?", seq)
	if err != nil {
		return nil, err
	}
	scans, err := collect(rows, scanScan)
	if err != nil {
		return nil, err
	}
	if len(scans) == 0 {
		return nil, model.ErrNotFound
	}
	return scans[0], nil
}

// scanWhere builds the WHERE clause + args shared by ListScans and CountScans.
func scanWhere(q model.ScanQuery) (string, []any) {
	var where []string
	var args []any
	if q.ProjectID != "" {
		where = append(where, "project_id = ?")
		args = append(args, q.ProjectID)
	}
	if q.BatchID != "" {
		where = append(where, "batch_id = ?")
		args = append(args, q.BatchID)
	}
	if q.ScheduleID != "" {
		where = append(where, "schedule_id = ?")
		args = append(args, q.ScheduleID)
	}
	if len(q.Statuses) > 0 {
		ph := make([]string, len(q.Statuses))
		for i, s := range q.Statuses {
			ph[i] = "?"
			args = append(args, string(s))
		}
		where = append(where, "status IN ("+strings.Join(ph, ",")+")")
	}
	if len(q.Pipelines) > 0 {
		ph := make([]string, len(q.Pipelines))
		for i, p := range q.Pipelines {
			ph[i] = "?"
			args = append(args, p)
		}
		where = append(where, "pipeline IN ("+strings.Join(ph, ",")+")")
	}
	if q.Search != "" {
		// Match the scan's pipeline or the linked target_set name (the UI
		// shows #seq · name). The LIKE pattern is case-insensitive under
		// SQLite's default ICU-free collation for ASCII; for CJK names the
		// substring match still works because LIKE compares raw bytes and
		// the target_set.name column is TEXT.
		pattern := "%" + q.Search + "%"
		where = append(where, "(pipeline LIKE ? OR EXISTS (SELECT 1 FROM target_set WHERE target_set.id = scan.target_set_id AND target_set.name LIKE ?))")
		args = append(args, pattern, pattern)
	}
	if len(where) > 0 {
		return " WHERE " + strings.Join(where, " AND "), args
	}
	return "", args
}

// CountScans returns the total matching a query (server-driven UI paging).
func (r *ScanRepo) CountScans(ctx context.Context, q model.ScanQuery) (int, error) {
	w, args := scanWhere(q)
	var n int
	//nolint:gosec // w is built only from fixed column names and ? placeholders
	err := r.db.QueryRowContext(ctx, `SELECT count(*) FROM scan`+w, args...).Scan(&n)
	return n, err
}

func (r *ScanRepo) ListScans(ctx context.Context, q model.ScanQuery) ([]*model.Scan, error) {
	w, args := scanWhere(q)
	//nolint:gosec // w is built only from fixed column names and ? placeholders
	sqlStr := scanSelect + w + " ORDER BY created_at DESC"
	if q.Limit > 0 {
		args = append(args, q.Limit)
		sqlStr += " LIMIT ?"
	}
	if q.Offset > 0 {
		args = append(args, q.Offset)
		sqlStr += " OFFSET ?"
	}
	rows, err := r.db.QueryContext(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanScan)
}

func (r *ScanRepo) ListActiveScans(ctx context.Context) ([]*model.Scan, error) {
	rows, err := r.db.QueryContext(ctx, scanSelect+" WHERE status IN ('pending','running','pausing','cancelling') ORDER BY created_at")
	if err != nil {
		return nil, err
	}
	return collect(rows, scanScan)
}

// DeleteScan removes a scan row; FK cascades wipe its stages, jobs, events,
// observations, outputs and cursors. Assets are project-level and survive.
func (r *ScanRepo) DeleteScan(ctx context.Context, id string) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM scan WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrNotFound
	}
	return nil
}

func (r *ScanRepo) UpdateScanStatus(ctx context.Context, id string, status model.ScanStatus, errMsg string) error {
	var (
		res sql.Result
		err error
	)
	now := formatTime(nowUTC())
	switch {
	case status == model.ScanRunning:
		res, err = r.db.ExecContext(ctx, `
UPDATE scan SET status = ?, error = ?, started_at = COALESCE(started_at, ?) WHERE id = ?`,
			string(status), errMsg, now, id)
	case status.Terminal():
		res, err = r.db.ExecContext(ctx, `
UPDATE scan SET status = ?, error = ?, finished_at = ? WHERE id = ?`,
			string(status), errMsg, now, id)
	default:
		res, err = r.db.ExecContext(ctx, `UPDATE scan SET status = ?, error = ? WHERE id = ?`,
			string(status), errMsg, id)
	}
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrNotFound
	}
	return nil
}

func (r *ScanRepo) UpdateScanStatusIfCurrent(ctx context.Context, id string, expected, status model.ScanStatus, errMsg string) (bool, error) {
	now := formatTime(nowUTC())
	var res sql.Result
	var err error
	switch {
	case status == model.ScanRunning:
		res, err = r.db.ExecContext(ctx, `
UPDATE scan SET status = ?, error = ?, started_at = COALESCE(started_at, ?) WHERE id = ? AND status = ?`,
			string(status), errMsg, now, id, string(expected))
	case status.Terminal():
		res, err = r.db.ExecContext(ctx, `
UPDATE scan SET status = ?, error = ?, finished_at = ? WHERE id = ? AND status = ?`,
			string(status), errMsg, now, id, string(expected))
	default:
		res, err = r.db.ExecContext(ctx, `UPDATE scan SET status = ?, error = ? WHERE id = ? AND status = ?`,
			string(status), errMsg, id, string(expected))
	}
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// SettleScan atomically finalizes a scan in one BEGIN IMMEDIATE
// transaction: it CAS-updates the scan to a terminal status, marks the
// target set done, and writes the final progress snapshot. The old
// settleScan did these as three independent writes — a transient DB error
// between them left the scan terminal (so ListActiveScans stopped
// returning it) but the target set/progress stale and the completion
// event missing, with no recovery path (XL-P1 finding).
//
// Returns (settled, progress, err): settled is false if the CAS did not
// match (another pass already settled it), true when this call finalized
// the scan; progress is the final snapshot written by this call (or the
// pre-existing one when settled is false), for the caller to emit in the
// completion event.
func (r *ScanRepo) SettleScan(ctx context.Context, scanID, targetSetID string, expected model.ScanStatus, status model.ScanStatus, errMsg string, progress model.ScanProgress) (bool, model.ScanProgress, error) {
	settled := false
	err := immediateTx(ctx, r.db, func(conn *sql.Conn) error {
		// 1. CAS scan to terminal. Only the holder of the current status
		//    settles, so two scheduler passes cannot both finalize.
		var res sql.Result
		var e error
		now := formatTime(nowUTC())
		if status.Terminal() {
			res, e = conn.ExecContext(ctx, `
UPDATE scan SET status = ?, error = ?, finished_at = ? WHERE id = ? AND status = ?`,
				string(status), errMsg, now, scanID, string(expected))
		} else {
			res, e = conn.ExecContext(ctx, `UPDATE scan SET status = ?, error = ? WHERE id = ? AND status = ?`,
				string(status), errMsg, scanID, string(expected))
		}
		if e != nil {
			return e
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			// Already settled by another pass; read the stored progress.
			p, rerr := readScanProgress(ctx, conn, scanID)
			if rerr != nil {
				return rerr
			}
			progress = p
			return nil
		}
		settled = true

		// 2. Mark the target set's targets done in the same transaction.
		//    UpdateTargetSetState updates the target table's state column
		//    (keyed by target_set_id), not target_set itself.
		if _, e := conn.ExecContext(ctx, `UPDATE target SET state = ? WHERE target_set_id = ?`, model.TargetStateDone, targetSetID); e != nil {
			return e
		}

		// 3. Write the final progress snapshot in the same transaction.
		if _, e := conn.ExecContext(ctx, `UPDATE scan SET progress = ? WHERE id = ?`, mustJSON(progress), scanID); e != nil {
			return e
		}
		return nil
	})
	return settled, progress, err
}

// readScanProgress reads the progress blob for a scan inside a transaction.
func readScanProgress(ctx context.Context, conn *sql.Conn, scanID string) (model.ScanProgress, error) {
	var raw []byte
	err := conn.QueryRowContext(ctx, `SELECT progress FROM scan WHERE id = ?`, scanID).Scan(&raw)
	if err != nil {
		return model.ScanProgress{}, err
	}
	var p model.ScanProgress
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &p)
	}
	return p, nil
}

// AcquireScheduler takes a short evaluation lease. Unlike the worker lease,
// this lock is intentionally held for only one state-machine pass: lifecycle
// calls and scheduler ticks therefore cannot interleave materialization and
// settlement, including when two processes share the same database.
func (r *ScanRepo) AcquireScheduler(ctx context.Context, scanID, owner, token string, ttl time.Duration) (bool, error) {
	if ttl <= 0 {
		ttl = 30 * time.Second
	}
	now := nowUTC()
	res, err := r.db.ExecContext(ctx, `
UPDATE scan SET scheduler_owner = ?, scheduler_token = ?, scheduler_expires_at = ?
WHERE id = ? AND (
    scheduler_expires_at IS NULL OR scheduler_expires_at < ? OR scheduler_token = ?
)`, owner, token, formatTime(now.Add(ttl)), scanID, formatTime(now), token)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

func (r *ScanRepo) ReleaseScheduler(ctx context.Context, scanID, token string) error {
	_, err := r.db.ExecContext(ctx, `
UPDATE scan SET scheduler_owner = '', scheduler_token = '', scheduler_expires_at = NULL
WHERE id = ? AND scheduler_token = ?`, scanID, token)
	return err
}

func (r *ScanRepo) UpdateScanProgress(ctx context.Context, id string, p model.ScanProgress) error {
	res, err := r.db.ExecContext(ctx, `UPDATE scan SET progress = ? WHERE id = ?`, mustJSON(p), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrNotFound
	}
	return nil
}

// ---------------------------------------------------------------------------
// Stages
// ---------------------------------------------------------------------------

func (r *ScanRepo) CreateStage(ctx context.Context, st *model.Stage) error {
	return createStage(ctx, r.db, st)
}

func createStage(ctx context.Context, q dbExec, st *model.Stage) error {
	deps := st.Deps
	if deps == nil {
		deps = []string{}
	}
	inputs := st.Inputs
	if inputs == nil {
		inputs = []model.StageInput{}
	}
	_, err := q.ExecContext(ctx, `
INSERT INTO scan_stage (id, scan_id, name, capability, ordinal, status, round, deps, inputs, feedback, optional, on_failure, batch, policy_snapshot,
    total_jobs, done_jobs, failed_jobs, findings, budget_used, error, created_at, started_at, finished_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		st.ID, st.ScanID, st.Name, st.Capability, st.Ordinal, string(st.Status), st.Round, mustJSON(deps), mustJSON(inputs),
		nullableJSON(st.Feedback), st.Optional, st.OnFailure, st.Batch, rawJSON(st.Policy), st.TotalJobs, st.DoneJobs, st.FailedJobs,
		st.Findings, st.BudgetUsed, st.Error, formatTime(st.CreatedAt), nullableTime(st.StartedAt), nullableTime(st.FinishedAt))
	return err
}

const stageSelect = `SELECT id, scan_id, name, capability, ordinal, status, round, deps, inputs, feedback, optional, on_failure, batch, policy_snapshot,
    total_jobs, done_jobs, failed_jobs, findings, budget_used, error, created_at, started_at, finished_at FROM scan_stage`

func scanStage(row *sql.Rows) (*model.Stage, error) {
	var st model.Stage
	var depsRaw, inputsRaw, feedbackRaw, policyRaw, createdRaw []byte
	var started, finished sql.NullString
	if err := row.Scan(&st.ID, &st.ScanID, &st.Name, &st.Capability, &st.Ordinal, &st.Status, &st.Round, &depsRaw, &inputsRaw,
		&feedbackRaw, &st.Optional, &st.OnFailure, &st.Batch, &policyRaw, &st.TotalJobs, &st.DoneJobs, &st.FailedJobs,
		&st.Findings, &st.BudgetUsed, &st.Error, &createdRaw, &started, &finished); err != nil {
		return nil, err
	}
	if len(feedbackRaw) > 0 && string(feedbackRaw) != "null" {
		_ = json.Unmarshal(feedbackRaw, &st.Feedback)
	}
	st.Deps = stringSlice(depsRaw)
	if len(inputsRaw) > 0 {
		_ = json.Unmarshal(inputsRaw, &st.Inputs)
	}
	st.Policy = json.RawMessage(policyRaw)
	st.CreatedAt = parseTime(createdRaw)
	st.StartedAt = scanTimePtr(started)
	st.FinishedAt = scanTimePtr(finished)
	return &st, nil
}

func (r *ScanRepo) GetStage(ctx context.Context, id string) (*model.Stage, error) {
	rows, err := r.db.QueryContext(ctx, stageSelect+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	stages, err := collect(rows, scanStage)
	if err != nil {
		return nil, err
	}
	if len(stages) == 0 {
		return nil, model.ErrNotFound
	}
	return stages[0], nil
}

func (r *ScanRepo) ListStages(ctx context.Context, scanID string) ([]*model.Stage, error) {
	rows, err := r.db.QueryContext(ctx, stageSelect+" WHERE scan_id = ? ORDER BY created_at, ordinal, rowid", scanID)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanStage)
}

func (r *ScanRepo) UpdateStageStatus(ctx context.Context, id string, status model.StageStatus, errMsg string) error {
	var (
		res sql.Result
		err error
	)
	now := formatTime(nowUTC())
	switch {
	case status == model.StageRunning:
		res, err = r.db.ExecContext(ctx, `
UPDATE scan_stage SET status = ?, error = ?, started_at = COALESCE(started_at, ?) WHERE id = ?`,
			string(status), errMsg, now, id)
	case status.Terminal():
		res, err = r.db.ExecContext(ctx, `
UPDATE scan_stage SET status = ?, error = ?, finished_at = ? WHERE id = ?`,
			string(status), errMsg, now, id)
	default:
		res, err = r.db.ExecContext(ctx, `UPDATE scan_stage SET status = ?, error = ? WHERE id = ?`,
			string(status), errMsg, id)
	}
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrNotFound
	}
	return nil
}

func (r *ScanRepo) UpdateStageProgress(ctx context.Context, id string, total, done, failed, findings int) error {
	res, err := r.db.ExecContext(ctx, `
UPDATE scan_stage SET total_jobs = ?, done_jobs = ?, failed_jobs = ?, findings = ? WHERE id = ?`,
		total, done, failed, findings, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrNotFound
	}
	return nil
}

// UpdateStageFeedback records the feedback round and budget usage of a stage.
func (r *ScanRepo) UpdateStageFeedback(ctx context.Context, id string, round, budgetUsed int) error {
	res, err := r.db.ExecContext(ctx, `
UPDATE scan_stage SET round = ?, budget_used = ? WHERE id = ?`, round, budgetUsed, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrNotFound
	}
	return nil
}
