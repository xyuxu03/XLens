package storage

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

type ProjectRepo struct {
	db *sql.DB
}

func NewProjectRepo(db *sql.DB) *ProjectRepo { return &ProjectRepo{db: db} }

func (r *ProjectRepo) CreateProject(ctx context.Context, p *asset.Project) error {
	domains := p.ScopeDomains
	if domains == nil {
		domains = []string{}
	}
	cidrs := p.ScopeCIDRs
	if cidrs == nil {
		cidrs = []string{}
	}
	// seq is assigned atomically from the table max (INSERT…SELECT on the
	// same table is single-statement-atomic under the SQLite single writer;
	// same pattern as scans, migration 0005).
	res, err := r.db.ExecContext(ctx, `
INSERT INTO project (seq, id, name, scope_domains, scope_cidrs, egress_policy, config, created_at)
SELECT COALESCE(MAX(seq), 0) + 1, ?, ?, ?, ?, ?, ?, ? FROM project`,
		p.ID, p.Name, mustJSON(domains), mustJSON(cidrs), mustJSON(p.EgressPolicy), mustJSON(p.Config), formatTime(p.CreatedAt))
	if isUniqueViolation(err) {
		return model.ErrConflict
	}
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil // duplicate id: idempotent create
	}
	// Read back the assigned seq for the caller/UI.
	_ = r.db.QueryRowContext(ctx, `SELECT seq FROM project WHERE id = ?`, p.ID).Scan(&p.Seq)
	return nil
}

const projectSelect = `SELECT id, seq, name, scope_domains, scope_cidrs, egress_policy, config, created_at FROM project`

func scanProject(row *sql.Rows) (*asset.Project, error) {
	var p asset.Project
	var domainsRaw, cidrsRaw, egressRaw, configRaw, createdRaw []byte
	if err := row.Scan(&p.ID, &p.Seq, &p.Name, &domainsRaw, &cidrsRaw, &egressRaw, &configRaw, &createdRaw); err != nil {
		return nil, err
	}
	p.ScopeDomains = stringSlice(domainsRaw)
	p.ScopeCIDRs = stringSlice(cidrsRaw)
	p.EgressPolicy = attrs(egressRaw)
	p.Config = attrs(configRaw)
	p.Group, _ = p.Config["group"].(string)
	p.CreatedAt = parseTime(createdRaw)
	return &p, nil
}

func (r *ProjectRepo) GetProject(ctx context.Context, id string) (*asset.Project, error) {
	rows, err := r.db.QueryContext(ctx, projectSelect+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	projects, err := collect(rows, scanProject)
	if err != nil {
		return nil, err
	}
	if len(projects) == 0 {
		return nil, model.ErrNotFound
	}
	return projects[0], nil
}

func (r *ProjectRepo) GetProjectBySeq(ctx context.Context, seq int) (*asset.Project, error) {
	rows, err := r.db.QueryContext(ctx, projectSelect+" WHERE seq = ?", seq)
	if err != nil {
		return nil, err
	}
	projects, err := collect(rows, scanProject)
	if err != nil {
		return nil, err
	}
	if len(projects) == 0 {
		return nil, model.ErrNotFound
	}
	return projects[0], nil
}

func (r *ProjectRepo) UpdateProjectScope(ctx context.Context, id string, domains, cidrs []string) error {
	if domains == nil {
		domains = []string{}
	}
	if cidrs == nil {
		cidrs = []string{}
	}
	res, err := r.db.ExecContext(ctx, `UPDATE project SET scope_domains = ?, scope_cidrs = ? WHERE id = ?`,
		mustJSON(domains), mustJSON(cidrs), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrNotFound
	}
	return nil
}

func (r *ProjectRepo) UpdateProjectEgress(ctx context.Context, id string, egress map[string]any) error {
	res, err := r.db.ExecContext(ctx, `UPDATE project SET egress_policy = ? WHERE id = ?`, mustJSON(egress), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrNotFound
	}
	return nil
}

func (r *ProjectRepo) UpdateProjectConfig(ctx context.Context, id string, config map[string]any) error {
	res, err := r.db.ExecContext(ctx, `UPDATE project SET config = ? WHERE id = ?`, mustJSON(config), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrNotFound
	}
	return nil
}

func (r *ProjectRepo) ListProjects(ctx context.Context) ([]*asset.Project, error) {
	rows, err := r.db.QueryContext(ctx, projectSelect+" ORDER BY name")
	if err != nil {
		return nil, err
	}
	return collect(rows, scanProject)
}

// DeleteProject removes a project atomically with its active-scan guard and
// notification detachment. CreateScanAggregate also uses BEGIN IMMEDIATE, so
// creation and deletion are serialized by the same SQLite write lock: a new
// scan either makes this delete fail with 409, or its insert fails after the
// project has been removed.
func (r *ProjectRepo) DeleteProject(ctx context.Context, id string) error {
	return r.DeleteProjectAtomic(ctx, id)
}

// DeleteProjectAtomic is the service-facing name for the transactional delete.
func (r *ProjectRepo) DeleteProjectAtomic(ctx context.Context, id string) error {
	return immediateTx(ctx, r.db, func(conn *sql.Conn) error {
		var active int
		if err := conn.QueryRowContext(ctx, `SELECT count(*) FROM scan WHERE project_id = ? AND status IN ('pending','running','pausing','cancelling')`, id).Scan(&active); err != nil {
			return err
		}
		if active > 0 {
			return fmt.Errorf("%w: project has an active scan; cancel it first", model.ErrInvalidState)
		}
		if _, err := conn.ExecContext(ctx, `UPDATE notification_channel SET project_id = '' WHERE project_id = ?`, id); err != nil {
			return err
		}
		if _, err := conn.ExecContext(ctx, `DELETE FROM ai_chat_message WHERE project_id = ?`, id); err != nil {
			return err
		}
		res, err := conn.ExecContext(ctx, `
DELETE FROM project
WHERE id = ?
  AND NOT EXISTS (
      SELECT 1 FROM scan
      WHERE project_id = ? AND status IN ('pending','running','pausing','cancelling')
  )`, id, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return model.ErrNotFound
		}
		return nil
	})
}
