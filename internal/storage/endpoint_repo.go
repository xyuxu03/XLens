package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

// EndpointRepo stores discovered web/API endpoints.
type EndpointRepo struct {
	db *pgxpool.Pool
}

func NewEndpointRepo(db *pgxpool.Pool) *EndpointRepo { return &EndpointRepo{db: db} }

func (r *EndpointRepo) UpsertEndpoint(ctx context.Context, e *model.Endpoint) error {
	params := e.Params
	if params == nil {
		params = []model.Param{}
	}
	_, err := r.db.Exec(ctx, `
INSERT INTO endpoint (id, project_id, method, url, params, content_type, status_code, source, confidence, first_seen, last_seen)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
ON CONFLICT (project_id, method, url) DO UPDATE SET
    params = EXCLUDED.params,
    content_type = CASE WHEN EXCLUDED.content_type = '' THEN endpoint.content_type ELSE EXCLUDED.content_type END,
    status_code = CASE WHEN EXCLUDED.status_code = 0 THEN endpoint.status_code ELSE EXCLUDED.status_code END,
    source = CASE WHEN EXCLUDED.source = '' THEN endpoint.source ELSE EXCLUDED.source END,
    confidence = EXCLUDED.confidence,
    last_seen = EXCLUDED.last_seen`,
		e.ID, e.ProjectID, e.Method, e.URL, mustJSON(params), e.ContentType, e.StatusCode,
		e.Source, e.Confidence, e.FirstSeen, e.LastSeen)
	return err
}

const endpointSelect = `SELECT id, project_id, method, url, params, content_type, status_code, source, confidence, first_seen, last_seen FROM endpoint`

func scanEndpoint(row pgx.CollectableRow) (*model.Endpoint, error) {
	var e model.Endpoint
	var paramsRaw []byte
	if err := row.Scan(&e.ID, &e.ProjectID, &e.Method, &e.URL, &paramsRaw, &e.ContentType,
		&e.StatusCode, &e.Source, &e.Confidence, &e.FirstSeen, &e.LastSeen); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(paramsRaw, &e.Params); err != nil {
		e.Params = nil
	}
	return &e, nil
}

func (r *EndpointRepo) GetEndpoint(ctx context.Context, id string) (*model.Endpoint, error) {
	rows, err := r.db.Query(ctx, endpointSelect+" WHERE id = $1", id)
	if err != nil {
		return nil, err
	}
	e, err := pgx.CollectOneRow(rows, scanEndpoint)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, model.ErrNotFound
		}
		return nil, err
	}
	return e, nil
}

func (r *EndpointRepo) ListEndpoints(ctx context.Context, q model.EndpointQuery) ([]*model.Endpoint, error) {
	var where []string
	var args []any
	add := func(clause string, vals ...any) {
		args = append(args, vals...)
		where = append(where, fmt.Sprintf(clause, placeholders(len(args)-len(vals)+1, len(vals))...))
	}
	if q.ProjectID != "" {
		add("project_id = %s", q.ProjectID)
	}
	if q.Method != "" {
		add("method = %s", strings.ToUpper(q.Method))
	}
	if q.Source != "" {
		add("source = %s", q.Source)
	}
	if q.Search != "" {
		add("url ILIKE %s", "%"+q.Search+"%")
	}
	sqlStr := endpointSelect
	if len(where) > 0 {
		sqlStr += " WHERE " + strings.Join(where, " AND ")
	}
	sqlStr += " ORDER BY url"
	if q.Limit > 0 {
		args = append(args, q.Limit)
		sqlStr += fmt.Sprintf(" LIMIT $%d", len(args))
	}
	if q.Offset > 0 {
		args = append(args, q.Offset)
		sqlStr += fmt.Sprintf(" OFFSET $%d", len(args))
	}
	rows, err := r.db.Query(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanEndpoint)
}
