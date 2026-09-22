package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

// EndpointRepo stores discovered web/API endpoints.
type EndpointRepo struct {
	db *sql.DB
}

func NewEndpointRepo(db *sql.DB) *EndpointRepo { return &EndpointRepo{db: db} }

func (r *EndpointRepo) UpsertEndpoint(ctx context.Context, e *model.Endpoint) error {
	params := e.Params
	if params == nil {
		params = []model.Param{}
	}
	_, err := r.db.ExecContext(ctx, `
INSERT INTO endpoint (id, project_id, method, url, params, content_type, status_code, source, confidence, from_url, first_seen, last_seen)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (project_id, method, url) DO UPDATE SET
    params = excluded.params,
    content_type = CASE WHEN excluded.content_type = '' THEN endpoint.content_type ELSE excluded.content_type END,
    status_code = CASE WHEN excluded.status_code = 0 THEN endpoint.status_code ELSE excluded.status_code END,
    source = CASE WHEN excluded.source = '' THEN endpoint.source ELSE excluded.source END,
    confidence = excluded.confidence,
    from_url = CASE WHEN excluded.from_url = '' THEN endpoint.from_url ELSE excluded.from_url END,
    last_seen = excluded.last_seen`,
		e.ID, e.ProjectID, e.Method, e.URL, mustJSON(params), e.ContentType, e.StatusCode,
		e.Source, e.Confidence, e.From, formatTime(e.FirstSeen), formatTime(e.LastSeen))
	return err
}

const endpointSelect = `SELECT id, project_id, method, url, params, content_type, status_code, source, confidence, from_url, first_seen, last_seen FROM endpoint`

func scanEndpoint(row *sql.Rows) (*model.Endpoint, error) {
	var e model.Endpoint
	var paramsRaw, firstRaw, lastRaw []byte
	if err := row.Scan(&e.ID, &e.ProjectID, &e.Method, &e.URL, &paramsRaw, &e.ContentType,
		&e.StatusCode, &e.Source, &e.Confidence, &e.From, &firstRaw, &lastRaw); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(paramsRaw, &e.Params); err != nil {
		e.Params = nil
	}
	e.FirstSeen = parseTime(firstRaw)
	e.LastSeen = parseTime(lastRaw)
	return &e, nil
}

func (r *EndpointRepo) GetEndpoint(ctx context.Context, id string) (*model.Endpoint, error) {
	rows, err := r.db.QueryContext(ctx, endpointSelect+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	endpoints, err := collect(rows, scanEndpoint)
	if err != nil {
		return nil, err
	}
	if len(endpoints) == 0 {
		return nil, model.ErrNotFound
	}
	return endpoints[0], nil
}

// CountEndpoints returns the total number of endpoints matching the query
// (pagination envelope, M5.1).
func (r *EndpointRepo) CountEndpoints(ctx context.Context, q model.EndpointQuery) (int, error) {
	var where []string
	var args []any
	add := func(clause string, vals ...any) {
		args = append(args, vals...)
		where = append(where, clause)
	}
	if q.ProjectID != "" {
		add("project_id = ?", q.ProjectID)
	}
	if q.Method != "" {
		add("method = ?", strings.ToUpper(q.Method))
	}
	if q.Source != "" {
		add("source = ?", q.Source)
	}
	if q.Search != "" {
		add("url LIKE ?", "%"+q.Search+"%")
	}
	sqlStr := "SELECT count(*) FROM endpoint"
	if len(where) > 0 {
		sqlStr += " WHERE " + strings.Join(where, " AND ")
	}
	var n int
	if err := r.db.QueryRowContext(ctx, sqlStr, args...).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

func (r *EndpointRepo) ListEndpoints(ctx context.Context, q model.EndpointQuery) ([]*model.Endpoint, error) {
	var where []string
	var args []any
	add := func(clause string, vals ...any) {
		args = append(args, vals...)
		where = append(where, clause)
	}
	if q.ProjectID != "" {
		add("project_id = ?", q.ProjectID)
	}
	if q.Method != "" {
		add("method = ?", strings.ToUpper(q.Method))
	}
	if q.Source != "" {
		add("source = ?", q.Source)
	}
	if q.Search != "" {
		add("url LIKE ?", "%"+q.Search+"%")
	}
	sqlStr := endpointSelect
	if len(where) > 0 {
		sqlStr += " WHERE " + strings.Join(where, " AND ")
	}
	sqlStr += " ORDER BY url"
	if q.Limit > 0 {
		args = append(args, q.Limit)
		sqlStr += " LIMIT ?"
	}
	if q.Offset > 0 {
		args = append(args, q.Offset)
		sqlStr += " OFFSET ?"
	}
	rows, err := r.db.QueryContext(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanEndpoint)
}
