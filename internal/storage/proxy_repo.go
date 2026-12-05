package storage

import (
	"context"
	"database/sql"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

// ProxyRepo persists the outbound-proxy pool entries.
type ProxyRepo struct {
	db *sql.DB
}

func NewProxyRepo(db *sql.DB) *ProxyRepo { return &ProxyRepo{db: db} }

const proxySelect = `SELECT id, name, url, scheme, enabled, note, created_at, updated_at FROM proxy`

func scanProxy(row *sql.Rows) (*model.Proxy, error) {
	var p model.Proxy
	var noteRaw, createdRaw, updatedRaw []byte
	if err := row.Scan(&p.ID, &p.Name, &p.URL, &p.Scheme, &p.Enabled, &noteRaw, &createdRaw, &updatedRaw); err != nil {
		return nil, err
	}
	p.Note = string(noteRaw)
	p.CreatedAt = parseTime(createdRaw)
	p.UpdatedAt = parseTime(updatedRaw)
	return &p, nil
}

func (r *ProxyRepo) CreateProxy(ctx context.Context, p *model.Proxy) error {
	_, err := r.db.ExecContext(ctx, `
INSERT INTO proxy (id, name, url, scheme, enabled, note, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		p.ID, p.Name, p.URL, p.Scheme, p.Enabled, p.Note, formatTime(p.CreatedAt), formatTime(p.UpdatedAt))
	return err
}

func (r *ProxyRepo) GetProxy(ctx context.Context, id string) (*model.Proxy, error) {
	rows, err := r.db.QueryContext(ctx, proxySelect+" WHERE id = $1", id)
	if err != nil {
		return nil, err
	}
	proxies, err := collect(rows, scanProxy)
	if err != nil {
		return nil, err
	}
	if len(proxies) == 0 {
		return nil, model.ErrNotFound
	}
	return proxies[0], nil
}

func (r *ProxyRepo) ListProxies(ctx context.Context) ([]*model.Proxy, error) {
	rows, err := r.db.QueryContext(ctx, proxySelect+" ORDER BY name")
	if err != nil {
		return nil, err
	}
	return collect(rows, scanProxy)
}

func (r *ProxyRepo) UpdateProxy(ctx context.Context, p *model.Proxy) error {
	res, err := r.db.ExecContext(ctx, `
UPDATE proxy SET name = $1, url = $2, scheme = $3, enabled = $4, note = $5, updated_at = $6 WHERE id = $7`,
		p.Name, p.URL, p.Scheme, p.Enabled, p.Note, formatTime(p.UpdatedAt), p.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrNotFound
	}
	return nil
}

func (r *ProxyRepo) DeleteProxy(ctx context.Context, id string) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM proxy WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrNotFound
	}
	return nil
}
