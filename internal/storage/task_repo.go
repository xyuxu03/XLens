package storage

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/xyuxu/xlens/internal/core/task"
)

type TaskRepo struct {
	db *pgxpool.Pool
}

func NewTaskRepo(db *pgxpool.Pool) *TaskRepo {
	return &TaskRepo{db: db}
}

func (r *TaskRepo) SaveTask(ctx context.Context, t *task.Task) error {
	_, err := r.db.Exec(ctx, `
INSERT INTO task (id, project_id, kind, params, status, partial_ok, error,
    total_jobs, done_jobs, failed_jobs, cancelled_jobs, findings, stats, created_at, started_at, finished_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)
ON CONFLICT (id) DO UPDATE SET
    kind = EXCLUDED.kind, params = EXCLUDED.params, status = EXCLUDED.status,
    partial_ok = EXCLUDED.partial_ok, error = EXCLUDED.error,
    total_jobs = EXCLUDED.total_jobs, done_jobs = EXCLUDED.done_jobs,
    failed_jobs = EXCLUDED.failed_jobs, cancelled_jobs = EXCLUDED.cancelled_jobs,
    findings = EXCLUDED.findings, stats = EXCLUDED.stats,
    started_at = EXCLUDED.started_at, finished_at = EXCLUDED.finished_at`,
		t.ID, t.ProjectID, t.Kind, mustJSON(t.Params), string(t.Status), t.PartialOK, t.Error,
		t.Progress.TotalJobs, t.Progress.DoneJobs, t.Progress.FailedJobs,
		t.Progress.CancelledJobs, t.Progress.Findings, mustJSON(t.Stats),
		t.CreatedAt, nullableTime(t.StartedAt), nullableTime(t.FinishedAt))
	return err
}

func nullableTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t
}

func (r *TaskRepo) SaveJob(ctx context.Context, j *task.Job) error {
	refs := j.InputRefs
	if refs == nil {
		refs = []string{}
	}
	_, err := r.db.Exec(ctx, `
INSERT INTO job (id, task_id, capability, params, input_refs, status, attempt, max_attempts, error, created_at, started_at, finished_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
ON CONFLICT (id) DO UPDATE SET
    params = EXCLUDED.params, input_refs = EXCLUDED.input_refs, status = EXCLUDED.status,
    attempt = EXCLUDED.attempt, max_attempts = EXCLUDED.max_attempts, error = EXCLUDED.error,
    started_at = EXCLUDED.started_at, finished_at = EXCLUDED.finished_at`,
		j.ID, j.TaskID, j.Capability, mustJSON(j.Params), mustJSON(refs), string(j.Status),
		j.Attempt, j.MaxAttempts, j.Error, j.CreatedAt, nullableTime(j.StartedAt), nullableTime(j.FinishedAt))
	return err
}

func (r *TaskRepo) GetTask(ctx context.Context, id string) (*task.Task, error) {
	rows, err := r.db.Query(ctx, taskSelect+` WHERE t.id = $1`, id)
	if err != nil {
		return nil, err
	}
	t, err := pgx.CollectOneRow(rows, scanTask)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, task.ErrNotFound
		}
		return nil, err
	}
	return t, nil
}

const taskSelect = `SELECT t.id, t.project_id, t.kind, t.params, t.status, t.partial_ok, t.error,
    t.total_jobs, t.done_jobs, t.failed_jobs, t.cancelled_jobs, t.findings, t.stats,
    t.created_at, t.started_at, t.finished_at FROM task t`

func scanTask(row pgx.CollectableRow) (*task.Task, error) {
	var t task.Task
	var kind, status string
	var paramsRaw, statsRaw []byte
	var startedAt, finishedAt *time.Time
	if err := row.Scan(&t.ID, &t.ProjectID, &kind, &paramsRaw, &status, &t.PartialOK, &t.Error,
		&t.Progress.TotalJobs, &t.Progress.DoneJobs, &t.Progress.FailedJobs,
		&t.Progress.CancelledJobs, &t.Progress.Findings, &statsRaw,
		&t.CreatedAt, &startedAt, &finishedAt); err != nil {
		return nil, err
	}
	t.Kind = kind
	t.Status = task.TaskStatus(status)
	t.Params = attrs(paramsRaw)
	t.Stats = attrs(statsRaw)
	if startedAt != nil {
		t.StartedAt = *startedAt
	}
	if finishedAt != nil {
		t.FinishedAt = *finishedAt
	}
	return &t, nil
}

func (r *TaskRepo) ListActiveTasks(ctx context.Context) ([]*task.Task, error) {
	rows, err := r.db.Query(ctx, taskSelect+`
WHERE t.status IN ('pending', 'planning', 'running', 'cancelling')`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanTask)
}

func (r *TaskRepo) ListTasksByProject(ctx context.Context, projectID string, limit int) ([]*task.Task, error) {
	rows, err := r.db.Query(ctx, taskSelect+`
WHERE t.project_id = $1 ORDER BY t.created_at DESC LIMIT $2`, projectID, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanTask)
}

func (r *TaskRepo) ListJobsByTask(ctx context.Context, taskID string) ([]*task.Job, error) {
	rows, err := r.db.Query(ctx, `
SELECT id, task_id, capability, params, input_refs, status, attempt, max_attempts, error, created_at, started_at, finished_at
FROM job WHERE task_id = $1 ORDER BY created_at`, taskID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (*task.Job, error) {
		var j task.Job
		var status string
		var paramsRaw, refsRaw []byte
		var startedAt, finishedAt *time.Time
		if err := row.Scan(&j.ID, &j.TaskID, &j.Capability, &paramsRaw, &refsRaw, &status,
			&j.Attempt, &j.MaxAttempts, &j.Error, &j.CreatedAt, &startedAt, &finishedAt); err != nil {
			return nil, err
		}
		j.Status = task.JobStatus(status)
		j.Params = attrs(paramsRaw)
		if err := json.Unmarshal(refsRaw, &j.InputRefs); err != nil {
			j.InputRefs = nil
		}
		if startedAt != nil {
			j.StartedAt = *startedAt
		}
		if finishedAt != nil {
			j.FinishedAt = *finishedAt
		}
		return &j, nil
	})
}
