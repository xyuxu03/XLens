package storage

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

type ProjectRepo struct {
	db *pgxpool.Pool
}

func NewProjectRepo(db *pgxpool.Pool) *ProjectRepo {
	return &ProjectRepo{db: db}
}

func (r *ProjectRepo) CreateProject(ctx context.Context, p *asset.Project) error {
	domains := p.ScopeDomains
	if domains == nil {
		domains = []string{}
	}
	cidrs := p.ScopeCIDRs
	if cidrs == nil {
		cidrs = []string{}
	}
	_, err := r.db.Exec(ctx, `
INSERT INTO project (id, name, scope_domains, scope_cidrs, egress_policy, config, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (id) DO NOTHING`,
		p.ID, p.Name, mustJSON(domains), mustJSON(cidrs), mustJSON(p.EgressPolicy), mustJSON(p.Config), p.CreatedAt)
	return err
}

const projectSelect = `SELECT id, name, scope_domains, scope_cidrs, egress_policy, config, created_at FROM project`

func scanProject(row pgx.CollectableRow) (*asset.Project, error) {
	var pr asset.Project
	var domainsRaw, cidrsRaw, egressRaw, configRaw []byte
	if err := row.Scan(&pr.ID, &pr.Name, &domainsRaw, &cidrsRaw, &egressRaw, &configRaw, &pr.CreatedAt); err != nil {
		return nil, err
	}
	pr.ScopeDomains = stringSlice(domainsRaw)
	pr.ScopeCIDRs = stringSlice(cidrsRaw)
	pr.EgressPolicy = attrs(egressRaw)
	pr.Config = attrs(configRaw)
	return &pr, nil
}

func (r *ProjectRepo) GetProject(ctx context.Context, id string) (*asset.Project, error) {
	rows, err := r.db.Query(ctx, projectSelect+` WHERE id = $1`, id)
	if err != nil {
		return nil, err
	}
	p, err := pgx.CollectOneRow(rows, scanProject)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, model.ErrNotFound
		}
		return nil, err
	}
	return p, nil
}

func (r *ProjectRepo) UpdateProjectScope(ctx context.Context, id string, domains, cidrs []string) error {
	if domains == nil {
		domains = []string{}
	}
	if cidrs == nil {
		cidrs = []string{}
	}
	tag, err := r.db.Exec(ctx, `UPDATE project SET scope_domains = $2, scope_cidrs = $3 WHERE id = $1`,
		id, mustJSON(domains), mustJSON(cidrs))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return model.ErrNotFound
	}
	return nil
}

func (r *ProjectRepo) UpdateProjectEgress(ctx context.Context, id string, egress map[string]any) error {
	tag, err := r.db.Exec(ctx, `UPDATE project SET egress_policy = $2 WHERE id = $1`, id, mustJSON(egress))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return model.ErrNotFound
	}
	return nil
}

func (r *ProjectRepo) ListProjects(ctx context.Context) ([]*asset.Project, error) {
	rows, err := r.db.Query(ctx, projectSelect+` ORDER BY name`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanProject)
}

func stringSlice(raw []byte) []string {
	var out []string
	if err := json.Unmarshal(raw, &out); err != nil {
		return []string{}
	}
	return out
}
