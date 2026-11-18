package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/xyuxu/xlens/internal/ai"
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
	if normalized, ok := ai.NormalizeEndpointURL(e.URL); ok {
		e.URL = normalized
	}
	e.Method = strings.ToUpper(strings.TrimSpace(e.Method))
	from := strings.TrimSpace(e.From)
	if normalized, ok := ai.NormalizeEndpointURL(from); ok {
		from = normalized
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	_, err = tx.ExecContext(ctx, `
INSERT INTO endpoint (id, project_id, method, url, params, content_type, status_code, auth_required, source, confidence, from_url, first_seen, last_seen)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (project_id, method, url) DO UPDATE SET
    params = CASE WHEN CAST(excluded.params AS TEXT) = '[]' AND CAST(endpoint.params AS TEXT) <> '[]' THEN endpoint.params ELSE excluded.params END,
    content_type = CASE WHEN excluded.content_type = '' THEN endpoint.content_type ELSE excluded.content_type END,
    status_code = CASE WHEN excluded.status_code = 0 THEN endpoint.status_code ELSE excluded.status_code END,
    auth_required = CASE WHEN endpoint.auth_required = 1 THEN endpoint.auth_required ELSE excluded.auth_required END,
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
		e.Source, e.Confidence, from, formatTime(e.FirstSeen), formatTime(e.LastSeen))
	if err != nil {
		return err
	}
	// Classify evidence explicitly. A matching source is same_evidence; a
	// different non-empty deterministic parser source is independent evidence.
	// A missing source never promotes an AI candidate.
	if from != "" {
		if _, err := tx.ExecContext(ctx, `
UPDATE ai_endpoint_candidate
SET promoted_endpoint_id = (SELECT id FROM endpoint WHERE project_id = ? AND method = ? AND url = ?),
    verification = 'same_evidence', updated_at = ?
WHERE project_id = ? AND method = ? AND url = ? AND promoted_endpoint_id = '' AND (
    from_url = ?
    OR EXISTS (SELECT 1 FROM ai_endpoint_candidate_observation o
               WHERE o.candidate_id = ai_endpoint_candidate.id AND o.from_url = ?)
)`,
			e.ProjectID, e.Method, e.URL, formatTime(e.LastSeen), e.ProjectID, e.Method, e.URL, from, from); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
UPDATE ai_endpoint_candidate
SET promoted_endpoint_id = (SELECT id FROM endpoint WHERE project_id = ? AND method = ? AND url = ?),
    verification = 'independently_reproduced', updated_at = ?
WHERE project_id = ? AND method = ? AND url = ? AND promoted_endpoint_id = ''`,
			e.ProjectID, e.Method, e.URL, formatTime(e.LastSeen), e.ProjectID, e.Method, e.URL); err != nil {
			return err
		}
	}
	return tx.Commit()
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

// endpointWhere builds the WHERE clause + args for an EndpointQuery. Shared
// by Count and List so the filters never drift between the two.
func endpointWhere(q model.EndpointQuery) (string, []any) {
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
	if q.Host != "" {
		// scheme://host prefix; covers http/https, optional port, optional path.
		host := q.Host
		add("url LIKE ? OR url LIKE ? OR url LIKE ? OR url LIKE ?",
			"http://"+host+"/%", "https://"+host+"/%", "http://"+host+":%", "https://"+host+":%")
	}
	if q.Path != "" {
		add("url LIKE ?", "%"+q.Path+"%")
	}
	if q.StatusCode != 0 {
		add("status_code = ?", q.StatusCode)
	}
	if q.AuthRequired != nil {
		if *q.AuthRequired {
			add("auth_required = 1")
		} else {
			add("auth_required = 0")
		}
	}
	if q.Param != "" {
		// params is a JSON array like [{"name":"id","in":"query"}]; a substring
		// match on the name field is sufficient and keeps the query indexable.
		add("params LIKE ?", `%"name":"`+q.Param+`"%`)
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
