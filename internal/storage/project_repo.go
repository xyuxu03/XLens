package storage

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/task"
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
INSERT INTO project (id, name, scope_domains, scope_cidrs, config, created_at)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (id) DO NOTHING`,
		p.ID, p.Name, mustJSON(domains), mustJSON(cidrs), mustJSON(p.Config), p.CreatedAt)
	return err
}

func (r *ProjectRepo) GetProject(ctx context.Context, id string) (*asset.Project, error) {
	return r.get(ctx, `SELECT id, name, scope_domains, scope_cidrs, config, created_at FROM project WHERE id = $1`, id)
}

func (r *ProjectRepo) get(ctx context.Context, sqlStr string, args ...any) (*asset.Project, error) {
	rows, err := r.db.Query(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	p, err := pgx.CollectOneRow(rows, func(row pgx.CollectableRow) (*asset.Project, error) {
		var pr asset.Project
		var domainsRaw, cidrsRaw, configRaw []byte
		if err := row.Scan(&pr.ID, &pr.Name, &domainsRaw, &cidrsRaw, &configRaw, &pr.CreatedAt); err != nil {
			return nil, err
		}
		pr.ScopeDomains = stringSlice(domainsRaw)
		pr.ScopeCIDRs = stringSlice(cidrsRaw)
		pr.Config = attrs(configRaw)
		return &pr, nil
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, task.ErrNotFound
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
		return task.ErrNotFound
	}
	return nil
}

func (r *ProjectRepo) ListProjects(ctx context.Context) ([]*asset.Project, error) {
	rows, err := r.db.Query(ctx, `SELECT id, name, scope_domains, scope_cidrs, config, created_at FROM project ORDER BY name`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (*asset.Project, error) {
		var pr asset.Project
		var domainsRaw, cidrsRaw, configRaw []byte
		if err := row.Scan(&pr.ID, &pr.Name, &domainsRaw, &cidrsRaw, &configRaw, &pr.CreatedAt); err != nil {
			return nil, err
		}
		pr.ScopeDomains = stringSlice(domainsRaw)
		pr.ScopeCIDRs = stringSlice(cidrsRaw)
		pr.Config = attrs(configRaw)
		return &pr, nil
	})
}

func stringSlice(raw []byte) []string {
	var out []string
	if err := json.Unmarshal(raw, &out); err != nil {
		return []string{}
	}
	return out
}
