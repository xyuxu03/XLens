package storage

import (
	"context"
	"database/sql"
	"errors"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

// ErrPipelineNotFound is returned when a pipeline does not exist.
var ErrPipelineNotFound = errors.New("pipeline not found")

// PipelineRepo persists user-defined pipelines in SQLite.
type PipelineRepo struct {
	db *sql.DB
}

func NewPipelineRepo(db *sql.DB) *PipelineRepo { return &PipelineRepo{db: db} }

const pipelineSelect = `SELECT id, seq, name, title, description, scope, COALESCE(project_id, ''), spec, schema_version, version, created_by, created_at, updated_at FROM pipeline`

func scanPipeline(row *sql.Rows) (*model.Pipeline, error) {
	var p model.Pipeline
	var spec, createdRaw, updatedRaw []byte
	if err := row.Scan(&p.ID, &p.Seq, &p.Name, &p.Title, &p.Description, &p.Scope, &p.ProjectID,
		&spec, &p.SchemaVersion, &p.Version, &p.CreatedBy, &createdRaw, &updatedRaw); err != nil {
		return nil, err
	}
	p.Spec = spec
	p.CreatedAt = parseTime(createdRaw)
	p.UpdatedAt = parseTime(updatedRaw)
	return &p, nil
}

func (r *PipelineRepo) CreatePipeline(ctx context.Context, p *model.Pipeline) error {
	_, err := r.db.ExecContext(ctx, `
INSERT INTO pipeline (id, seq, name, title, description, scope, project_id, spec, schema_version, version, created_by, created_at, updated_at)
SELECT ?, COALESCE(MAX(seq), 0) + 1, ?, ?, ?, ?, NULLIF(?, ''), ?, ?, ?, ?, ?, ? FROM pipeline`,
		p.ID, p.Name, p.Title, p.Description, p.Scope, p.ProjectID, string(p.Spec),
		p.SchemaVersion, p.Version, p.CreatedBy, formatTime(p.CreatedAt), formatTime(p.UpdatedAt))
	if err != nil {
		return err
	}
	return r.db.QueryRowContext(ctx, `SELECT seq FROM pipeline WHERE id = ?`, p.ID).Scan(&p.Seq)
}

func (r *PipelineRepo) GetPipeline(ctx context.Context, id string) (*model.Pipeline, error) {
	rows, err := r.db.QueryContext(ctx, pipelineSelect+` WHERE id = ?`, id)
	if err != nil {
		return nil, err
	}
	return collectOne(rows, scanPipeline, ErrPipelineNotFound)
}

func (r *PipelineRepo) GetPipelineBySeq(ctx context.Context, seq int) (*model.Pipeline, error) {
	rows, err := r.db.QueryContext(ctx, pipelineSelect+` WHERE seq = ?`, seq)
	if err != nil {
		return nil, err
	}
	return collectOne(rows, scanPipeline, ErrPipelineNotFound)
}

func (r *PipelineRepo) GetPipelineByName(ctx context.Context, name string) (*model.Pipeline, error) {
	rows, err := r.db.QueryContext(ctx, pipelineSelect+` WHERE name = ?`, name)
	if err != nil {
		return nil, err
	}
	return collectOne(rows, scanPipeline, ErrPipelineNotFound)
}

func (r *PipelineRepo) ListPipelines(ctx context.Context, projectID string) ([]*model.Pipeline, error) {
	q := pipelineSelect + ` WHERE scope = 'global'`
	args := []any{}
	if projectID != "" {
		q += ` OR project_id = ?`
		args = append(args, projectID)
	}
	q += ` ORDER BY seq`
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanPipeline)
}

func (r *PipelineRepo) UpdatePipeline(ctx context.Context, p *model.Pipeline) error {
	res, err := r.db.ExecContext(ctx, `
UPDATE pipeline SET name = ?, title = ?, description = ?, scope = ?, project_id = NULLIF(?, ''),
       spec = ?, schema_version = ?, version = ?, updated_at = ?
WHERE id = ?`,
		p.Name, p.Title, p.Description, p.Scope, p.ProjectID, string(p.Spec),
		p.SchemaVersion, p.Version, formatTime(p.UpdatedAt), p.ID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrPipelineNotFound
	}
	return r.db.QueryRowContext(ctx, `SELECT seq FROM pipeline WHERE id = ?`, p.ID).Scan(&p.Seq)
}

func (r *PipelineRepo) DeletePipeline(ctx context.Context, id string) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM pipeline WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrPipelineNotFound
	}
	return nil
}

// collectOne reads at most one row, mapping the empty result to notFound.
func collectOne[T any](rows *sql.Rows, scan func(*sql.Rows) (T, error), notFound error) (T, error) {
	defer func() { _ = rows.Close() }()
	var zero T
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return zero, err
		}
		return zero, notFound
	}
	return scan(rows)
}
