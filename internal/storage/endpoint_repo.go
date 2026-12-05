package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

// EndpointRepo stores discovered web/API endpoints.
type EndpointRepo struct {
	db *sql.DB
}

func NewEndpointRepo(db *sql.DB) *EndpointRepo { return &EndpointRepo{db: db} }

func (r *EndpointRepo) UpsertEndpoint(ctx context.Context, e *model.Endpoint) error {
	return withTx(ctx, r.db, func(tx *sql.Tx) error {
		return upsertEndpointTx(ctx, tx, e)
	})
}

// upsertEndpointTx is the endpoint upsert shared by the single-finding path
// and the finding-batch writer (one flushed batch = one transaction).
func upsertEndpointTx(ctx context.Context, tx *sql.Tx, e *model.Endpoint) error {
	params := e.Params
	if params == nil {
		params = []model.Param{}
	}
	if normalized, err := asset.NormalizeURL(e.URL); err == nil {
		e.URL = normalized
	}
	e.Method = strings.ToUpper(strings.TrimSpace(e.Method))
	from := strings.TrimSpace(e.From)
	if normalized, err := asset.NormalizeURL(from); err == nil {
		from = normalized
	}
	if _, err := tx.ExecContext(ctx, `
INSERT INTO endpoint (id, project_id, method, url, params, content_type, status_code, auth_required, source, confidence, from_url, first_seen, last_seen)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
ON CONFLICT (project_id, method, url) DO UPDATE SET
    params = CASE WHEN excluded.params = '[]'::jsonb AND endpoint.params <> '[]'::jsonb THEN endpoint.params ELSE excluded.params END,
    content_type = CASE WHEN excluded.content_type = '' THEN endpoint.content_type ELSE excluded.content_type END,
    status_code = CASE WHEN excluded.status_code = 0 THEN endpoint.status_code ELSE excluded.status_code END,
    auth_required = CASE WHEN endpoint.auth_required THEN endpoint.auth_required ELSE excluded.auth_required END,
    source = CASE
        WHEN excluded.source = '' THEN endpoint.source
        WHEN endpoint.confidence = 'authoritative' AND excluded.confidence <> 'authoritative' THEN endpoint.source
        WHEN endpoint.confidence = 'candidate' AND excluded.confidence = 'weak' THEN endpoint.source
        ELSE excluded.source END,
    confidence = CASE
        WHEN endpoint.confidence = 'authoritative' THEN endpoint.confidence
        WHEN endpoint.confidence = 'candidate' AND excluded.confidence = 'weak' THEN endpoint.confidence
        ELSE excluded.confidence END,
    from_url = CASE WHEN excluded.from_url = '' THEN endpoint.from_url ELSE excluded.from_url END,
    last_seen = excluded.last_seen`,
		e.ID, e.ProjectID, e.Method, e.URL, mustJSON(params), e.ContentType, e.StatusCode, e.AuthRequired,
		e.Source, e.Confidence, from, formatTime(e.FirstSeen), formatTime(e.LastSeen)); err != nil {
		return err
	}
	return nil
}

const endpointSelect = `SELECT id, project_id, method, url, params, content_type, status_code, auth_required, source, confidence, from_url, first_seen, last_seen FROM endpoint`

func scanEndpoint(row *sql.Rows) (*model.Endpoint, error) {
	var e model.Endpoint
	var paramsRaw, firstRaw, lastRaw []byte
	if err := row.Scan(&e.ID, &e.ProjectID, &e.Method, &e.URL, &paramsRaw, &e.ContentType,
		&e.StatusCode, &e.AuthRequired, &e.Source, &e.Confidence, &e.From, &firstRaw, &lastRaw); err != nil {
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
	rows, err := r.db.QueryContext(ctx, endpointSelect+" WHERE id = $1", id)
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

// endpointWhere builds the WHERE clause + args for an EndpointQuery. Shared
// by Count and List so the filters never drift between the two.
func endpointWhere(q model.EndpointQuery) (string, []any) {
	var where []string
	var args []any
	arg := func(v any) string {
		args = append(args, v)
		return "$" + itoa(len(args))
	}
	add := func(clause string) { where = append(where, clause) }
	if q.ProjectID != "" {
		add("project_id = " + arg(q.ProjectID))
	}
	if q.Method != "" {
		add("method = " + arg(strings.ToUpper(q.Method)))
	}
	if q.Source != "" {
		add("source = " + arg(q.Source))
	}
	if q.Confidence != "" {
		add("confidence = " + arg(q.Confidence))
	}
	if q.Search != "" {
		add("url ILIKE " + arg("%"+q.Search+"%"))
	}
	if q.Host != "" {
		// scheme://host prefix; covers http/https, optional port, optional path.
		host := q.Host
		add("url ILIKE " + arg("http://"+host+"/%") + " OR url ILIKE " + arg("https://"+host+"/%") +
			" OR url ILIKE " + arg("http://"+host+":%") + " OR url ILIKE " + arg("https://"+host+":%"))
	}
	if q.Path != "" {
		add("url ILIKE " + arg("%"+q.Path+"%"))
	}
	if q.StatusCode != 0 {
		add("status_code = " + arg(q.StatusCode))
	}
	if q.AuthRequired != nil {
		add("auth_required = " + arg(*q.AuthRequired))
	}
	if q.Param != "" {
		// params is a JSON array like [{"name":"id","in":"query"}]; a substring
		// match on the name field is sufficient and keeps the query indexable.
		add("params::text ILIKE " + arg(`%"name":"`+q.Param+`"%`))
	}
	if len(where) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(where, " AND "), args
}

// CountEndpoints returns the total number of endpoints matching the query
// (pagination envelope, M5.1).
func (r *EndpointRepo) CountEndpoints(ctx context.Context, q model.EndpointQuery) (int, error) {
	where, args := endpointWhere(q)
	sqlStr := "SELECT count(*) FROM endpoint" + where
	var n int
	if err := r.db.QueryRowContext(ctx, sqlStr, args...).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

func (r *EndpointRepo) ListEndpoints(ctx context.Context, q model.EndpointQuery) ([]*model.Endpoint, error) {
	where, args := endpointWhere(q)
	// #nosec G202 -- built from constant clauses + bound args only
	sqlStr := endpointSelect + where
	sqlStr += " ORDER BY url"
	if q.Limit > 0 {
		args = append(args, q.Limit)
		sqlStr += " LIMIT $" + itoa(len(args))
	}
	if q.Offset > 0 {
		args = append(args, q.Offset)
		sqlStr += " OFFSET $" + itoa(len(args))
	}
	rows, err := r.db.QueryContext(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanEndpoint)
}
