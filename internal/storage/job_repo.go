package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

// JobRepo is the durable PostgreSQL job queue with lease semantics.
// Leasing uses SELECT ... FOR UPDATE SKIP LOCKED so concurrent workers never
// claim the same job; RequeueExpired reclaims abandoned leases.
type JobRepo struct {
	db *sql.DB
}

func NewJobRepo(db *sql.DB) *JobRepo { return &JobRepo{db: db} }

const jobInsert = `
INSERT INTO job (id, scan_id, stage_id, capability, input_kind, inputs, dedup_key, status,
    attempt, max_attempts, error, policy, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
ON CONFLICT (stage_id, dedup_key) DO NOTHING`

func (r *JobRepo) EnqueueJob(ctx context.Context, j *model.Job) (bool, error) {
	status := j.Status
	if status == "" {
		status = model.JobQueued
	}
	res, err := r.db.ExecContext(ctx, jobInsert,
		j.ID, j.ScanID, j.StageID, j.Capability, j.InputKind, rawJSON(j.Inputs), j.DedupKey,
		string(status), j.Attempt, j.MaxAttempts, j.Error, rawJSON(j.Policy), formatTime(j.CreatedAt))
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (r *JobRepo) EnqueueJobs(ctx context.Context, jobs []*model.Job) (int, error) {
	created := 0
	err := withTx(ctx, r.db, func(conn *sql.Tx) error {
		for _, j := range jobs {
			status := j.Status
			if status == "" {
				status = model.JobQueued
			}
			res, err := conn.ExecContext(ctx, jobInsert,
				j.ID, j.ScanID, j.StageID, j.Capability, j.InputKind, rawJSON(j.Inputs), j.DedupKey,
				string(status), j.Attempt, j.MaxAttempts, j.Error, rawJSON(j.Policy), formatTime(j.CreatedAt))
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n > 0 {
				created++
			}
		}
		return nil
	})
	return created, err
}

const jobSelect = `SELECT id, scan_id, stage_id, capability, input_kind, inputs, dedup_key, status,
    attempt, max_attempts, error, policy, lease_owner, lease_token, lease_expires_at, heartbeat_at,
    created_at, started_at, finished_at FROM job`

func scanJob(row *sql.Rows) (*model.Job, error) {
	var j model.Job
	var status string
	var inputsRaw, createdRaw []byte
	var policyRaw []byte
	var leaseExpires, heartbeat, started, finished sql.NullString
	if err := row.Scan(&j.ID, &j.ScanID, &j.StageID, &j.Capability, &j.InputKind, &inputsRaw, &j.DedupKey,
		&status, &j.Attempt, &j.MaxAttempts, &j.Error, &policyRaw, &j.LeaseOwner, &j.LeaseToken, &leaseExpires, &heartbeat,
		&createdRaw, &started, &finished); err != nil {
		return nil, err
	}
	j.Status = model.JobStatus(status)
	j.Inputs = json.RawMessage(inputsRaw)
	if len(policyRaw) > 0 {
		j.Policy = json.RawMessage(policyRaw)
	}
	j.CreatedAt = parseTime(createdRaw)
	j.LeaseExpiresAt = scanTimePtr(leaseExpires)
	j.HeartbeatAt = scanTimePtr(heartbeat)
	j.StartedAt = scanTimePtr(started)
	j.FinishedAt = scanTimePtr(finished)
	return &j, nil
}

func (r *JobRepo) GetJob(ctx context.Context, id string) (*model.Job, error) {
	rows, err := r.db.QueryContext(ctx, jobSelect+" WHERE id = $1", id)
	if err != nil {
		return nil, err
	}
	jobs, err := collect(rows, scanJob)
	if err != nil {
		return nil, err
	}
	if len(jobs) == 0 {
		return nil, model.ErrNotFound
	}
	return jobs[0], nil
}

func (r *JobRepo) ListJobsByStage(ctx context.Context, stageID string) ([]*model.Job, error) {
	rows, err := r.db.QueryContext(ctx, jobSelect+" WHERE stage_id = $1 ORDER BY created_at", stageID)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanJob)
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

func (r *JobRepo) CountJobsByStage(ctx context.Context, stageID string) (*model.JobCounts, error) {
	return r.countBy(ctx, `SELECT status, count(*) FROM job WHERE stage_id = $1 GROUP BY status`, stageID)
}

// CountJobStatusByScan tallies jobs of a scan grouped by status.
func (r *JobRepo) CountJobStatusByScan(ctx context.Context, scanID string) (*model.JobCounts, error) {
	return r.countBy(ctx, `SELECT status, count(*) FROM job WHERE scan_id = $1 GROUP BY status`, scanID)
}

func (r *JobRepo) countBy(ctx context.Context, query string, arg string) (*model.JobCounts, error) {
	rows, err := r.db.QueryContext(ctx, query, arg)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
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

// LeaseJob atomically claims the oldest queued job for a capability. The
// candidate row is locked with FOR UPDATE SKIP LOCKED, so concurrent workers
// (including multiple processes) never double-lease. Only jobs of scans in
// pending/running are leasable (pause-drain semantics, ADR 0003).
func (r *JobRepo) LeaseJob(ctx context.Context, capability, owner string, ttl time.Duration) (*model.Job, error) {
	var claimed *model.Job
	err := withTx(ctx, r.db, func(conn *sql.Tx) error {
		var jobID string
		err := conn.QueryRowContext(ctx, `
SELECT j.id FROM job j
JOIN scan s ON s.id = j.scan_id
WHERE j.status = 'queued' AND j.capability = $1
  AND s.status IN ('pending', 'running')
ORDER BY j.created_at
FOR UPDATE OF j SKIP LOCKED
LIMIT 1`, capability).Scan(&jobID)
		if err != nil {
			if isNoRows(err) {
				return model.ErrNotFound
			}
			return err
		}

		now := nowUTC()
		expires := now.Add(ttl)
		leaseToken := uuid.NewString()
		res, err := conn.ExecContext(ctx, `
UPDATE job SET
    status = 'leased',
    attempt = attempt + 1,
    lease_owner = $1,
    lease_token = $2,
    lease_expires_at = $3,
    heartbeat_at = $4,
    started_at = COALESCE(started_at, $5)
WHERE id = $6 AND status = 'queued'`,
			owner, leaseToken, formatTime(expires), formatTime(now), formatTime(now), jobID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return model.ErrNotFound
		}

		// Read the leased job back on the same connection.
		var j model.Job
		var status string
		var inputsRaw, policyRaw, createdRaw []byte
		var leaseExpires, heartbeat, started, finished sql.NullString
		err = conn.QueryRowContext(ctx, jobSelect+" WHERE id = $1", jobID).
			Scan(&j.ID, &j.ScanID, &j.StageID, &j.Capability, &j.InputKind, &inputsRaw, &j.DedupKey,
				&status, &j.Attempt, &j.MaxAttempts, &j.Error, &policyRaw, &j.LeaseOwner, &j.LeaseToken, &leaseExpires, &heartbeat,
				&createdRaw, &started, &finished)
		if err != nil {
			return err
		}
		j.Status = model.JobStatus(status)
		j.Inputs = json.RawMessage(inputsRaw)
		if len(policyRaw) > 0 {
			j.Policy = json.RawMessage(policyRaw)
		}
		j.CreatedAt = parseTime(createdRaw)
		j.LeaseExpiresAt = scanTimePtr(leaseExpires)
		j.HeartbeatAt = scanTimePtr(heartbeat)
		j.StartedAt = scanTimePtr(started)
		j.FinishedAt = scanTimePtr(finished)
		claimed = &j
		return nil
	})
	if err != nil {
		return nil, err
	}
	return claimed, nil
}

func (r *JobRepo) MarkJobRunning(ctx context.Context, jobID, owner, leaseToken string) error {
	now := formatTime(nowUTC())
	res, err := r.db.ExecContext(ctx, `
UPDATE job SET status = 'running'
WHERE id = $1 AND lease_owner = $2 AND lease_token = $3 AND status = 'leased'
  AND lease_expires_at IS NOT NULL AND lease_expires_at >= $4`,
		jobID, owner, leaseToken, now)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrLeaseLost
	}
	return nil
}

func (r *JobRepo) Heartbeat(ctx context.Context, jobID, owner, leaseToken string, ttl time.Duration) error {
	now := nowUTC()
	nowRaw := formatTime(now)
	res, err := r.db.ExecContext(ctx, `
UPDATE job SET heartbeat_at = $1, lease_expires_at = $2
WHERE id = $3 AND lease_owner = $4 AND lease_token = $5 AND status IN ('leased', 'running')
  AND lease_expires_at IS NOT NULL AND lease_expires_at >= $6`,
		formatTime(now), formatTime(now.Add(ttl)), jobID, owner, leaseToken, nowRaw)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrLeaseLost
	}
	return nil
}

func (r *JobRepo) CompleteJob(ctx context.Context, jobID, owner, leaseToken string) error {
	now := formatTime(nowUTC())
	res, err := r.db.ExecContext(ctx, `
UPDATE job SET status = 'done', error = '', finished_at = $1, lease_owner = '', lease_token = '', lease_expires_at = NULL
WHERE id = $2 AND lease_owner = $3 AND lease_token = $4 AND status IN ('leased', 'running')
  AND lease_expires_at IS NOT NULL AND lease_expires_at >= $5`,
		now, jobID, owner, leaseToken, now)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrLeaseLost
	}
	return nil
}

func (r *JobRepo) FailJob(ctx context.Context, jobID, owner, leaseToken, errMsg string, retry bool) error {
	now := formatTime(nowUTC())
	res, err := r.db.ExecContext(ctx, `
UPDATE job SET
    status = CASE WHEN $1 AND attempt < max_attempts THEN 'queued' ELSE 'failed' END,
    error = $2,
    lease_owner = '',
    lease_token = '',
    lease_expires_at = NULL,
    heartbeat_at = NULL,
    finished_at = CASE WHEN $3 AND attempt < max_attempts THEN NULL ELSE $4::timestamptz END
WHERE id = $5 AND lease_owner = $6 AND lease_token = $7 AND status IN ('leased', 'running')
  AND lease_expires_at IS NOT NULL AND lease_expires_at >= $8`,
		retry, errMsg, retry, now, jobID, owner, leaseToken, now)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrLeaseLost
	}
	return nil
}

func (r *JobRepo) RequeueExpired(ctx context.Context) (int, error) {
	now := formatTime(nowUTC())
	claimed := 0
	// Lock candidate rows with SKIP LOCKED so concurrent reapers divide the
	// expired set instead of blocking; each row is then transitioned once.
	err := withTx(ctx, r.db, func(conn *sql.Tx) error {
		rows, err := conn.QueryContext(ctx, `
SELECT id, attempt, max_attempts FROM job
WHERE status IN ('leased', 'running') AND lease_expires_at IS NOT NULL AND lease_expires_at < $1
FOR UPDATE SKIP LOCKED`, now)
		if err != nil {
			return err
		}
		type expired struct {
			id          string
			attempt     int
			maxAttempts int
		}
		var candidates []expired
		for rows.Next() {
			var e expired
			if err := rows.Scan(&e.id, &e.attempt, &e.maxAttempts); err != nil {
				_ = rows.Close()
				return err
			}
			candidates = append(candidates, e)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return err
		}
		_ = rows.Close()

		for _, e := range candidates {
			if e.attempt >= e.maxAttempts {
				_, err := conn.ExecContext(ctx, `
UPDATE job SET status = 'dead', error = 'lease expired', lease_owner = '', lease_token = '',
    lease_expires_at = NULL, heartbeat_at = NULL, finished_at = $1
WHERE id = $2 AND status IN ('leased', 'running')`, now, e.id)
				if err != nil {
					return err
				}
				continue
			}
			_, err := conn.ExecContext(ctx, `
UPDATE job SET status = 'queued', error = '', lease_owner = '', lease_token = '',
    lease_expires_at = NULL, heartbeat_at = NULL, finished_at = NULL
WHERE id = $1 AND status IN ('leased', 'running') AND lease_expires_at < $2`, e.id, now)
			if err != nil {
				return err
			}
			claimed++
		}
		return nil
	})
	return claimed, err
}

func (r *JobRepo) CancelJobsByScan(ctx context.Context, scanID string) (int, error) {
	res, err := r.db.ExecContext(ctx, `
UPDATE job SET status = 'cancelled', finished_at = $1, lease_owner = '', lease_token = '', lease_expires_at = NULL
WHERE scan_id = $2 AND status IN ('queued', 'leased', 'running')`,
		formatTime(nowUTC()), scanID)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// RequeueFailedByScan requeues failed/dead jobs with attempt reset to 0
// (retry_scan semantics, ADR 0006).
func (r *JobRepo) RequeueFailedByScan(ctx context.Context, scanID string) (int, error) {
	res, err := r.db.ExecContext(ctx, `
UPDATE job SET status = 'queued', attempt = 0, error = '',
    lease_owner = '', lease_token = '', lease_expires_at = NULL, heartbeat_at = NULL, finished_at = NULL
WHERE scan_id = $1 AND status IN ('failed', 'dead')`, scanID)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

func (r *JobRepo) ListQueuedCapabilities(ctx context.Context) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT DISTINCT capability FROM job WHERE status = 'queued'`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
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
