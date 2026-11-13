package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

const endpointCandidateSelect = `SELECT id, project_id, run_id, scan_id, method, url, params, auth_required, confidence, source, from_url, evidence_refs, model, prompt_version, promoted_endpoint_id, created_at, updated_at FROM ai_endpoint_candidate`

func scanEndpointCandidate(row *sql.Rows) (*model.EndpointCandidate, error) {
	var c model.EndpointCandidate
	var paramsRaw, refsRaw, createdRaw, updatedRaw []byte
	if err := row.Scan(&c.ID, &c.ProjectID, &c.RunID, &c.ScanID, &c.Method, &c.URL, &paramsRaw,
		&c.AuthRequired, &c.Confidence, &c.Source, &c.FromURL, &refsRaw, &c.Model, &c.PromptVersion,
		&c.PromotedEndpointID, &createdRaw, &updatedRaw); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(paramsRaw, &c.Params); err != nil {
		c.Params = nil
	}
	if err := json.Unmarshal(refsRaw, &c.EvidenceRefs); err != nil {
		c.EvidenceRefs = nil
	}
	c.CreatedAt = parseTime(createdRaw)
	c.UpdatedAt = parseTime(updatedRaw)
	return &c, nil
}

// UpsertEndpointCandidates persists one AI-inferred candidate. It never
// touches the canonical endpoint table.
func (r *EndpointRepo) UpsertEndpointCandidates(ctx context.Context, c *model.EndpointCandidate) error {
	params := c.Params
	if params == nil {
		params = []model.Param{}
	}
	refs := c.EvidenceRefs
	if refs == nil {
		refs = []string{}
	}
	_, err := r.db.ExecContext(ctx, `
INSERT INTO ai_endpoint_candidate (id, project_id, run_id, scan_id, method, url, params, auth_required, confidence, source, from_url, evidence_refs, model, prompt_version, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (project_id, method, url) DO UPDATE SET
    params = CASE WHEN CAST(excluded.params AS TEXT) = '[]' THEN ai_endpoint_candidate.params ELSE excluded.params END,
    auth_required = CASE WHEN ai_endpoint_candidate.auth_required = 1 THEN 1 ELSE excluded.auth_required END,
    confidence = CASE WHEN ai_endpoint_candidate.confidence = 'candidate' THEN ai_endpoint_candidate.confidence ELSE excluded.confidence END,
    from_url = CASE WHEN excluded.from_url = '' THEN ai_endpoint_candidate.from_url ELSE excluded.from_url END,
    run_id = CASE WHEN excluded.run_id = '' THEN ai_endpoint_candidate.run_id ELSE excluded.run_id END,
    scan_id = CASE WHEN excluded.scan_id = '' THEN ai_endpoint_candidate.scan_id ELSE excluded.scan_id END,
    evidence_refs = excluded.evidence_refs,
    model = CASE WHEN excluded.model = '' THEN ai_endpoint_candidate.model ELSE excluded.model END,
    prompt_version = CASE WHEN excluded.prompt_version = '' THEN ai_endpoint_candidate.prompt_version ELSE excluded.prompt_version END,
    updated_at = excluded.updated_at`,
		c.ID, c.ProjectID, c.RunID, c.ScanID, c.Method, c.URL, mustJSON(params), c.AuthRequired,
		c.Confidence, c.Source, c.FromURL, mustJSON(refs), c.Model, c.PromptVersion,
		formatTime(c.CreatedAt), formatTime(c.UpdatedAt))
	return err
}

func (r *EndpointRepo) ListEndpointCandidates(ctx context.Context, q model.EndpointCandidateQuery) ([]*model.EndpointCandidate, error) {
	where, args := endpointCandidateWhere(q)
	limit := q.Limit
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	offset := q.Offset
	if offset < 0 {
		offset = 0
	}
	args = append(args, limit, offset)
	rows, err := r.db.QueryContext(ctx, endpointCandidateSelect+where+" ORDER BY created_at DESC, id LIMIT ? OFFSET ?", args...)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanEndpointCandidate)
}

func (r *EndpointRepo) CountEndpointCandidates(ctx context.Context, q model.EndpointCandidateQuery) (int, error) {
	where, args := endpointCandidateWhere(q)
	var total int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM ai_endpoint_candidate`+where, args...).Scan(&total); err != nil {
		return 0, err
	}
	return total, nil
}

func endpointCandidateWhere(q model.EndpointCandidateQuery) (string, []any) {
	var clauses []string
	var args []any
	if strings.TrimSpace(q.ProjectID) != "" {
		clauses = append(clauses, "project_id = ?")
		args = append(args, q.ProjectID)
	}
	if strings.TrimSpace(q.RunID) != "" {
		clauses = append(clauses, "run_id = ?")
		args = append(args, q.RunID)
	}
	if q.Promoted != nil {
		if *q.Promoted {
			clauses = append(clauses, "promoted_endpoint_id <> ''")
		} else {
			clauses = append(clauses, "promoted_endpoint_id = ''")
		}
	}
	if len(clauses) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(clauses, " AND "), args
}
