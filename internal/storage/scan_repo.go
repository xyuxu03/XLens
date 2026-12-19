package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

// ScanRepo persists scans and their stages.
type ScanRepo struct {
	db *sql.DB
}

func NewScanRepo(db *sql.DB) *ScanRepo { return &ScanRepo{db: db} }

// dbExec is satisfied by both *sql.DB and *sql.Tx, so the row-writing
// helpers can run either standalone or inside a transaction.
type dbExec interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func (r *ScanRepo) CreateScan(ctx context.Context, s *model.Scan) error {
	return createScan(ctx, r.db, s)
}

func createScan(ctx context.Context, q dbExec, s *model.Scan) error {
	progress := mustJSON(s.Progress)
	// seq comes from a PostgreSQL sequence so concurrent scan creation cannot
	// collide on the unique scan.seq index. RETURNING reads the assigned value
	// back with the same statement, so the aggregate path reads it inside the
	// same transaction and any read failure fails the insert itself.
	return q.QueryRowContext(ctx, `
INSERT INTO scan (id, seq, project_id, target_set_id, batch_id, schedule_id, pipeline, policy_snapshot, status, progress, error, created_at, started_at, finished_at)
VALUES ($1, nextval('scan_seq_num'), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
RETURNING seq`,
		s.ID, s.ProjectID, s.TargetSetID, s.BatchID, s.ScheduleID, s.Pipeline, rawJSON(s.Policy), string(s.Status),
		progress, s.Error, formatTime(s.CreatedAt), nullableTime(s.StartedAt), nullableTime(s.FinishedAt)).Scan(&s.Seq)
}

// CreateScanAggregate creates the target set, the scan header and every stage
// in one transaction. Without it a mid-plan failure (e.g. the fifth stage
// insert) left an orphaned target set + scan + partial stages behind, and a
// user retry created a second copy.
func (r *ScanRepo) CreateScanAggregate(ctx context.Context, ts *model.TargetSet, targets []*model.Target, sc *model.Scan, stages []*model.Stage) error {
	err := withTx(ctx, r.db, func(conn *sql.Tx) error {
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
// PostgreSQL names the index in the error, so unrelated unique violations are
// not remapped.
func isScheduleActiveViolation(err error) bool {
	pgErr := postgresError(err)
	return pgErr != nil && pgErr.Code == "23505" && pgErr.ConstraintName == "scan_schedule_active"
}

const scanSelect = `SELECT id, seq, project_id, target_set_id, batch_id, schedule_id, pipeline, policy_snapshot, status, progress, error, created_at, started_at, finished_at FROM scan`

func scanScan(row *sql.Rows) (*model.Scan, error) {
	var s model.Scan
	var policyRaw, progressRaw, createdRaw []byte
	var started, finished sql.NullString
	if err := row.Scan(&s.ID, &s.Seq, &s.ProjectID, &s.TargetSetID, &s.BatchID, &s.ScheduleID, &s.Pipeline, &policyRaw, &s.Status,
		&progressRaw, &s.Error, &createdRaw, &started, &finished); err != nil {
		return nil, err
	}
	s.Policy = json.RawMessage(policyRaw)
	if err := json.Unmarshal(progressRaw, &s.Progress); err != nil {
		return nil, err
	}
	s.CreatedAt = parseTime(createdRaw)
	s.StartedAt = scanTimePtr(started)
	s.FinishedAt = scanTimePtr(finished)
	return &s, nil
}

func (r *ScanRepo) GetScan(ctx context.Context, id string) (*model.Scan, error) {
	rows, err := r.db.QueryContext(ctx, scanSelect+" WHERE id = $1", id)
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
	rows, err := r.db.QueryContext(ctx, scanSelect+" WHERE seq = $1", seq)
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
	arg := func(v any) string {
		args = append(args, v)
		return "$" + itoa(len(args))
	}
	if q.ProjectID != "" {
		where = append(where, "project_id = "+arg(q.ProjectID))
	}
	if q.BatchID != "" {
		where = append(where, "batch_id = "+arg(q.BatchID))
	}
	if q.ScheduleID != "" {
		where = append(where, "schedule_id = "+arg(q.ScheduleID))
	}
	if len(q.Statuses) > 0 {
		ph := make([]string, len(q.Statuses))
		for i, s := range q.Statuses {
			ph[i] = arg(string(s))
		}
		where = append(where, "status IN ("+strings.Join(ph, ",")+")")
	}
	if len(q.Pipelines) > 0 {
		ph := make([]string, len(q.Pipelines))
		for i, p := range q.Pipelines {
			ph[i] = arg(p)
		}
		where = append(where, "pipeline IN ("+strings.Join(ph, ",")+")")
	}
	if q.Search != "" {
		// Match the scan's pipeline or the linked target_set name (the UI
		// shows #seq · name). ILIKE matches PostgreSQL's case-insensitive
		// search semantics for ASCII; CJK substring matching is unaffected.
		pattern := "%" + q.Search + "%"
		where = append(where, "(pipeline ILIKE "+arg(pattern)+" OR EXISTS (SELECT 1 FROM target_set WHERE target_set.id = scan.target_set_id AND target_set.name ILIKE "+arg(pattern)+"))")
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
	//nolint:gosec // w is built only from fixed column names and $n placeholders
	err := r.db.QueryRowContext(ctx, `SELECT count(*) FROM scan`+w, args...).Scan(&n)
	return n, err
}

func (r *ScanRepo) ListScans(ctx context.Context, q model.ScanQuery) ([]*model.Scan, error) {
	w, args := scanWhere(q)
	// Stable ordering: created_at alone ties for scans created in the same
	// transaction (batches, bulk imports), so paging could revisit/skip rows.
	// seq is unique per scan, making (created_at DESC, seq DESC) a total order.
	//nolint:gosec // w is built only from fixed column names and $n placeholders
	sqlStr := scanSelect + w + " ORDER BY created_at DESC, seq DESC"
	if q.Limit > 0 {
		args = append(args, q.Limit)
		sqlStr += " LIMIT $" + itoa(len(args))
	}
	if q.Offset > 0 {
		args = append(args, q.Offset)
		sqlStr += " OFFSET $" + itoa(len(args))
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
	res, err := r.db.ExecContext(ctx, `DELETE FROM scan WHERE id = $1`, id)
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
UPDATE scan SET status = $1, error = $2, started_at = COALESCE(started_at, $3) WHERE id = $4`,
			string(status), errMsg, now, id)
	case status.Terminal():
		res, err = r.db.ExecContext(ctx, `
UPDATE scan SET status = $1, error = $2, finished_at = $3 WHERE id = $4`,
			string(status), errMsg, now, id)
	default:
		res, err = r.db.ExecContext(ctx, `UPDATE scan SET status = $1, error = $2 WHERE id = $3`,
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
	case status == model.ScanCancelling:
		// Cancellation is a terminal-intent transition from any non-terminal
		// state. Using the expected status as a strict CAS races a concurrent
		// pending->running/pausing transition and spuriously returns 409 even
		// though the scan is still cancellable. Terminal rows are excluded.
		res, err = r.db.ExecContext(ctx, `
UPDATE scan SET status = $1, error = $2 WHERE id = $3 AND status IN ('pending','running','pausing','paused','cancelling')`,
			string(status), errMsg, id)
	case status == model.ScanRunning:
		res, err = r.db.ExecContext(ctx, `
UPDATE scan SET status = $1, error = $2, started_at = COALESCE(started_at, $3) WHERE id = $4 AND status = $5`,
			string(status), errMsg, now, id, string(expected))
	case status.Terminal():
		res, err = r.db.ExecContext(ctx, `
UPDATE scan SET status = $1, error = $2, finished_at = $3 WHERE id = $4 AND status = $5`,
			string(status), errMsg, now, id, string(expected))
	default:
		res, err = r.db.ExecContext(ctx, `UPDATE scan SET status = $1, error = $2 WHERE id = $3 AND status = $4`,
			string(status), errMsg, id, string(expected))
	}
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// SettleScanWithEvents finalizes a scan AND appends its terminal-event rows
// in the SAME PostgreSQL transaction: the status/target/progress writes and
// the scan_completed / scan_failed event become visible atomically, so a
// reader can never observe a terminal scan without its terminal event, nor
// the event without the transition. Any event write failure rolls the WHOLE
// settle back — status, target state and progress stay unchanged — so the
// scan cannot end up terminal with a missing (or wrong) terminal event; the
// next scheduler pass retries the settlement. On any error (event append or
// commit) settled is false.
//
// events are appended only when this call wins the status CAS: a losing pass
// (settled=false) appends nothing, so two racing passes cannot double-emit.
// Events go LAST, right before commit, so their BIGSERIAL seq stays ordered
// after the run's non-terminal events (scan_started, stage_*).
func (r *ScanRepo) SettleScanWithEvents(ctx context.Context, scanID, targetSetID string, expected model.ScanStatus, status model.ScanStatus, errMsg string, progress model.ScanProgress, events []*model.ScanEvent) (bool, model.ScanProgress, error) {
	settled := false
	err := withTx(ctx, r.db, func(conn *sql.Tx) error {
		ok, p, e := settleScanTx(ctx, conn, scanID, targetSetID, expected, status, errMsg, progress)
		if e != nil {
			return e
		}
		progress = p
		if !ok {
			return nil // another pass settled it: no terminal events to append
		}
		for _, ev := range events {
			var seq int64
			if e := appendEventTx(ctx, conn, ev, &seq); e != nil {
				return fmt.Errorf("settle scan %s: append terminal event %q: %w", scanID, ev.Type, e)
			}
		}
		// The whole settlement body (status CAS + target/progress + terminal
		// events) fits in the transaction; settled only survives if the
		// commit below succeeds too.
		settled = true
		return nil
	})
	if err != nil {
		// An event-append failure (or a commit failure) means the settlement
		// did NOT happen: the scan stays unsettled for the next pass. Never
		// report settled=true together with an error.
		settled = false
	}
	return settled, progress, err
}

// settleScanTx is the settlement core behind SettleScanWithEvents. Inside the
// caller's transaction it:
//  1. CAS-updates the scan to `status` — only the holder of `expected`
//     settles, so two scheduler passes cannot both finalize;
//  2. marks the target set's target rows done;
//  3. writes the final progress snapshot.
//
// It returns whether this call settled the scan; when it did not, the
// progress stored by the winner is returned for the caller.
func settleScanTx(ctx context.Context, conn *sql.Tx, scanID, targetSetID string, expected model.ScanStatus, status model.ScanStatus, errMsg string, progress model.ScanProgress) (bool, model.ScanProgress, error) {
	// 1. CAS scan to terminal. Only the holder of the current status
	//    settles, so two scheduler passes cannot both finalize.
	var res sql.Result
	var err error
	now := formatTime(nowUTC())
	if status.Terminal() {
		res, err = conn.ExecContext(ctx, `
UPDATE scan SET status = $1, error = $2, finished_at = $3 WHERE id = $4 AND status = $5`,
			string(status), errMsg, now, scanID, string(expected))
	} else {
		res, err = conn.ExecContext(ctx, `UPDATE scan SET status = $1, error = $2 WHERE id = $3 AND status = $4`,
			string(status), errMsg, scanID, string(expected))
	}
	if err != nil {
		return false, progress, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		// Already settled by another pass; read the stored progress.
		p, rerr := readScanProgress(ctx, conn, scanID)
		if rerr != nil {
			return false, progress, rerr
		}
		return false, p, nil
	}

	// 2. Mark the target set's targets done in the same transaction.
	//    UpdateTargetSetState updates the target table's state column
	//    (keyed by target_set_id), not target_set itself.
	if _, err := conn.ExecContext(ctx, `UPDATE target SET state = $1 WHERE target_set_id = $2`, model.TargetStateDone, targetSetID); err != nil {
		return false, progress, err
	}

	// 3. Write the final progress snapshot in the same transaction.
	if _, err := conn.ExecContext(ctx, `UPDATE scan SET progress = $1 WHERE id = $2`, mustJSON(progress), scanID); err != nil {
		return false, progress, err
	}
	return true, progress, nil
}

// readScanProgress reads the progress blob for a scan inside a transaction.
func readScanProgress(ctx context.Context, conn *sql.Tx, scanID string) (model.ScanProgress, error) {
	var raw []byte
	err := conn.QueryRowContext(ctx, `SELECT progress FROM scan WHERE id = $1`, scanID).Scan(&raw)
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
UPDATE scan SET scheduler_owner = $1, scheduler_token = $2, scheduler_expires_at = $3
WHERE id = $4 AND (
    scheduler_expires_at IS NULL OR scheduler_expires_at < $5 OR scheduler_token = $6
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
WHERE id = $1 AND scheduler_token = $2`, scanID, token)
	return err
}

func (r *ScanRepo) UpdateScanProgress(ctx context.Context, id string, p model.ScanProgress) error {
	res, err := r.db.ExecContext(ctx, `UPDATE scan SET progress = $1 WHERE id = $2`, mustJSON(p), id)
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
INSERT INTO scan_stage (id, scan_id, name, capability, ordinal, status, deps, inputs, optional, on_failure, batch, policy_snapshot,
    total_jobs, done_jobs, failed_jobs, findings, error, created_at, started_at, finished_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20)`,
		st.ID, st.ScanID, st.Name, st.Capability, st.Ordinal, string(st.Status), mustJSON(deps), mustJSON(inputs),
		st.Optional, st.OnFailure, st.Batch, rawJSON(st.Policy), st.TotalJobs, st.DoneJobs, st.FailedJobs,
		st.Findings, st.Error, formatTime(st.CreatedAt), nullableTime(st.StartedAt), nullableTime(st.FinishedAt))
	return err
}

const stageSelect = `SELECT id, scan_id, name, capability, ordinal, status, deps, inputs, optional, on_failure, batch, policy_snapshot,
    total_jobs, done_jobs, failed_jobs, findings, error, created_at, started_at, finished_at FROM scan_stage`

func scanStage(row *sql.Rows) (*model.Stage, error) {
	var st model.Stage
	var depsRaw, inputsRaw, policyRaw, createdRaw []byte
	var started, finished sql.NullString
	if err := row.Scan(&st.ID, &st.ScanID, &st.Name, &st.Capability, &st.Ordinal, &st.Status, &depsRaw, &inputsRaw,
		&st.Optional, &st.OnFailure, &st.Batch, &policyRaw, &st.TotalJobs, &st.DoneJobs, &st.FailedJobs,
		&st.Findings, &st.Error, &createdRaw, &started, &finished); err != nil {
		return nil, err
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
	rows, err := r.db.QueryContext(ctx, stageSelect+" WHERE id = $1", id)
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
	rows, err := r.db.QueryContext(ctx, stageSelect+" WHERE scan_id = $1 ORDER BY created_at, ordinal, id", scanID)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanStage)
}

// stageSummarySelect projects the stage columns the read-only summary view
// needs; policy_snapshot is deliberately not read (it can carry credentials
// and is never part of the summary contract).
const stageSummarySelect = `SELECT id, scan_id, name, capability, ordinal, status, deps, inputs, optional, on_failure, batch,
    total_jobs, done_jobs, failed_jobs, findings, error, created_at, started_at, finished_at FROM scan_stage`

// scanStageSummary decodes a summary projection row. Policy stays nil so the
// snapshot is neither read nor serialized.
func scanStageSummary(row *sql.Rows) (*model.Stage, error) {
	var st model.Stage
	var depsRaw, inputsRaw, createdRaw []byte
	var started, finished sql.NullString
	if err := row.Scan(&st.ID, &st.ScanID, &st.Name, &st.Capability, &st.Ordinal, &st.Status, &depsRaw, &inputsRaw,
		&st.Optional, &st.OnFailure, &st.Batch, &st.TotalJobs, &st.DoneJobs, &st.FailedJobs,
		&st.Findings, &st.Error, &createdRaw, &started, &finished); err != nil {
		return nil, err
	}
	st.Deps = stringSlice(depsRaw)
	if len(inputsRaw) > 0 {
		_ = json.Unmarshal(inputsRaw, &st.Inputs)
	}
	st.CreatedAt = parseTime(createdRaw)
	st.StartedAt = scanTimePtr(started)
	st.FinishedAt = scanTimePtr(finished)
	return &st, nil
}

// ListStageSummaries returns a scan's stages without reading their policy
// snapshots. It backs the lightweight detail summary view.
func (r *ScanRepo) ListStageSummaries(ctx context.Context, scanID string) ([]*model.Stage, error) {
	rows, err := r.db.QueryContext(ctx, stageSummarySelect+" WHERE scan_id = $1 ORDER BY created_at, ordinal, id", scanID)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanStageSummary)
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
UPDATE scan_stage SET status = $1, error = $2, started_at = COALESCE(started_at, $3) WHERE id = $4`,
			string(status), errMsg, now, id)
	case status.Terminal():
		res, err = r.db.ExecContext(ctx, `
UPDATE scan_stage SET status = $1, error = $2, finished_at = $3 WHERE id = $4`,
			string(status), errMsg, now, id)
	default:
		res, err = r.db.ExecContext(ctx, `UPDATE scan_stage SET status = $1, error = $2 WHERE id = $3`,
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
UPDATE scan_stage SET total_jobs = $1, done_jobs = $2, failed_jobs = $3, findings = $4 WHERE id = $5`,
		total, done, failed, findings, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrNotFound
	}
	return nil
}
