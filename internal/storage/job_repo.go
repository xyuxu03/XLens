package storage

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

// JobRepo is the durable PostgreSQL job queue with lease semantics.
// Leasing uses FOR UPDATE SKIP LOCKED so concurrent workers never claim the
// same job; expired leases are reclaimed by RequeueExpired (the reaper).
type JobRepo struct {
	db *pgxpool.Pool
}

func NewJobRepo(db *pgxpool.Pool) *JobRepo { return &JobRepo{db: db} }

func (r *JobRepo) EnqueueJob(ctx context.Context, j *model.Job) (bool, error) {
	tag, err := r.db.Exec(ctx, `
INSERT INTO job (id, scan_id, stage_id, capability, input_kind, inputs, dedup_key, status,
    attempt, max_attempts, error, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
ON CONFLICT (stage_id, dedup_key) WHERE dedup_key <> '' DO NOTHING`,
		j.ID, j.ScanID, j.StageID, j.Capability, j.InputKind, rawJSON(j.Inputs), j.DedupKey,
		string(j.Status), j.Attempt, j.MaxAttempts, j.Error, j.CreatedAt)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (r *JobRepo) EnqueueJobs(ctx context.Context, jobs []*model.Job) (int, error) {
	if len(jobs) == 0 {
		return 0, nil
	}
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	created := 0
	for _, j := range jobs {
		tag, err := tx.Exec(ctx, `
INSERT INTO job (id, scan_id, stage_id, capability, input_kind, inputs, dedup_key, status,
    attempt, max_attempts, error, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
ON CONFLICT (stage_id, dedup_key) WHERE dedup_key <> '' DO NOTHING`,
			j.ID, j.ScanID, j.StageID, j.Capability, j.InputKind, rawJSON(j.Inputs), j.DedupKey,
			string(j.Status), j.Attempt, j.MaxAttempts, j.Error, j.CreatedAt)
		if err != nil {
			return 0, err
		}
		if tag.RowsAffected() > 0 {
			created++
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return created, nil
}

const jobSelect = `SELECT id, scan_id, stage_id, capability, input_kind, inputs, dedup_key, status,
    attempt, max_attempts, error, lease_owner, lease_expires_at, heartbeat_at,
    created_at, started_at, finished_at FROM job`

func scanJob(row pgx.CollectableRow) (*model.Job, error) {
	var j model.Job
	var status string
	if err := row.Scan(&j.ID, &j.ScanID, &j.StageID, &j.Capability, &j.InputKind, &j.Inputs, &j.DedupKey,
		&status, &j.Attempt, &j.MaxAttempts, &j.Error, &j.LeaseOwner, &j.LeaseExpiresAt, &j.HeartbeatAt,
		&j.CreatedAt, &j.StartedAt, &j.FinishedAt); err != nil {
		return nil, err
	}
	j.Status = model.JobStatus(status)
	return &j, nil
}

func (r *JobRepo) GetJob(ctx context.Context, id string) (*model.Job, error) {
	rows, err := r.db.Query(ctx, jobSelect+" WHERE id = $1", id)
	if err != nil {
		return nil, err
	}
	j, err := pgx.CollectOneRow(rows, scanJob)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, model.ErrNotFound
		}
		return nil, err
	}
	return j, nil
}

func (r *JobRepo) ListJobsByStage(ctx context.Context, stageID string) ([]*model.Job, error) {
	rows, err := r.db.Query(ctx, jobSelect+" WHERE stage_id = $1 ORDER BY created_at", stageID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanJob)
}

func (r *JobRepo) CountJobsByStage(ctx context.Context, stageID string) (*model.JobCounts, error) {
	rows, err := r.db.Query(ctx, `SELECT status, count(*) FROM job WHERE stage_id = $1 GROUP BY status`, stageID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	c := &model.JobCounts{}
	for rows.Next() {
		var status string
		var n int
		if err := rows.Scan(&status, &n); err != nil {
			return nil, err
		}
		c.Total += n
		switch model.JobStatus(status) {
		case model.JobQueued:
			c.Queued = n
		case model.JobLeased:
			c.Leased = n
		case model.JobRunning:
			c.Running = n
		case model.JobDone:
			c.Done = n
		case model.JobFailed:
			c.Failed = n
		case model.JobCancelled:
			c.Cancelled = n
		case model.JobDead:
			c.Dead = n
		}
	}
	return c, rows.Err()
}

func (r *JobRepo) LeaseJob(ctx context.Context, capability, owner string, ttl time.Duration) (*model.Job, error) {
	// Only jobs of scans that may still make progress are leased; this is the
	// storage-level basis of pause/cancel (drain stops new leases).
	rows, err := r.db.Query(ctx, `
WITH next AS (
    SELECT j.id FROM job j
    JOIN scan s ON s.id = j.scan_id
    WHERE j.status = 'queued' AND j.capability = $1
      AND s.status IN ('pending', 'running')
    ORDER BY j.created_at
    FOR UPDATE SKIP LOCKED OF j
    LIMIT 1
)
UPDATE job SET
    status = 'leased',
    attempt = attempt + 1,
    lease_owner = $2,
    lease_expires_at = now() + make_interval(secs => $3),
    heartbeat_at = now(),
    started_at = COALESCE(started_at, now())
FROM next WHERE job.id = next.id
RETURNING job.id, job.scan_id, job.stage_id, job.capability, job.input_kind, job.inputs, job.dedup_key,
    job.status, job.attempt, job.max_attempts, job.error, job.lease_owner, job.lease_expires_at,
    job.heartbeat_at, job.created_at, job.started_at, job.finished_at`,
		capability, owner, ttl.Seconds())
	if err != nil {
		return nil, err
	}
	j, err := pgx.CollectOneRow(rows, scanJob)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, model.ErrNotFound
		}
		return nil, err
	}
	return j, nil
}

func (r *JobRepo) Heartbeat(ctx context.Context, jobID, owner string, ttl time.Duration) error {
	tag, err := r.db.Exec(ctx, `
UPDATE job SET heartbeat_at = now(), lease_expires_at = now() + make_interval(secs => $3)
WHERE id = $1 AND lease_owner = $2 AND status IN ('leased', 'running')`,
		jobID, owner, ttl.Seconds())
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return model.ErrLeaseLost
	}
	return nil
}

func (r *JobRepo) CompleteJob(ctx context.Context, jobID, owner string) error {
	tag, err := r.db.Exec(ctx, `
UPDATE job SET status = 'done', error = '', finished_at = now(),
    lease_owner = '', lease_expires_at = NULL
WHERE id = $1 AND lease_owner = $2 AND status IN ('leased', 'running')`, jobID, owner)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return model.ErrLeaseLost
	}
	return nil
}

func (r *JobRepo) FailJob(ctx context.Context, jobID, owner, errMsg string, retry bool) error {
	tag, err := r.db.Exec(ctx, `
UPDATE job SET
    status = CASE WHEN $3 AND attempt < max_attempts THEN 'queued'::text ELSE 'failed'::text END,
    error = $4,
    lease_owner = CASE WHEN $3 AND attempt < max_attempts THEN ''::text ELSE lease_owner END,
    lease_expires_at = CASE WHEN $3 AND attempt < max_attempts THEN NULL ELSE lease_expires_at END,
    heartbeat_at = CASE WHEN $3 AND attempt < max_attempts THEN NULL ELSE heartbeat_at END,
    finished_at = CASE WHEN $3 AND attempt < max_attempts THEN NULL ELSE now() END
WHERE id = $1 AND lease_owner = $2 AND status IN ('leased', 'running')`,
		jobID, owner, retry, errMsg)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return model.ErrLeaseLost
	}
	return nil
}

func (r *JobRepo) RequeueExpired(ctx context.Context) (int, error) {
	tag, err := r.db.Exec(ctx, `
UPDATE job SET
    status = CASE WHEN attempt < max_attempts THEN 'queued'::text ELSE 'dead'::text END,
    error = CASE WHEN attempt < max_attempts THEN error ELSE 'lease expired' END,
    lease_owner = '', lease_expires_at = NULL, heartbeat_at = NULL,
    finished_at = CASE WHEN attempt < max_attempts THEN NULL ELSE now() END
WHERE status IN ('leased', 'running') AND lease_expires_at IS NOT NULL AND lease_expires_at < now()`)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

func (r *JobRepo) CancelJobsByScan(ctx context.Context, scanID string) (int, error) {
	tag, err := r.db.Exec(ctx, `
UPDATE job SET status = 'cancelled', finished_at = now(), lease_owner = '', lease_expires_at = NULL
WHERE scan_id = $1 AND status IN ('queued', 'leased', 'running')`, scanID)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

// RequeueFailedByScan requeues failed/dead jobs with attempt reset to 0.
// CountJobStatusByScan tallies jobs of a scan grouped by status.
func (r *JobRepo) CountJobStatusByScan(ctx context.Context, scanID string) (*model.JobCounts, error) {
	rows, err := r.db.Query(ctx, `SELECT status, count(*) FROM job WHERE scan_id = $1 GROUP BY status`, scanID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	c := &model.JobCounts{}
	for rows.Next() {
		var status string
		var n int
		if err := rows.Scan(&status, &n); err != nil {
			return nil, err
		}
		tallyJobStatus(c, model.JobStatus(status), n)
	}
	return c, rows.Err()
}

func tallyJobStatus(c *model.JobCounts, status model.JobStatus, n int) {
	c.Total += n
	switch status {
	case model.JobQueued:
		c.Queued = n
	case model.JobLeased:
		c.Leased = n
	case model.JobRunning:
		c.Running = n
	case model.JobDone:
		c.Done = n
	case model.JobFailed:
		c.Failed = n
	case model.JobCancelled:
		c.Cancelled = n
	case model.JobDead:
		c.Dead = n
	}
}

func (r *JobRepo) RequeueFailedByScan(ctx context.Context, scanID string) (int, error) {
	tag, err := r.db.Exec(ctx, `
UPDATE job SET status = 'queued', attempt = 0, error = '',
    lease_owner = '', lease_expires_at = NULL, heartbeat_at = NULL, finished_at = NULL
WHERE scan_id = $1 AND status IN ('failed', 'dead')`, scanID)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

func (r *JobRepo) ListQueuedCapabilities(ctx context.Context) ([]string, error) {
	rows, err := r.db.Query(ctx, `SELECT DISTINCT capability FROM job WHERE status = 'queued'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
