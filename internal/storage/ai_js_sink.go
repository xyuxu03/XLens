package storage

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/xyuxu/xlens/internal/ai"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

// WriteJSEndpoints implements ai.JSEndpointSink. AI-inferred endpoints are
// stored as candidates: they never touch the canonical endpoint table. A
// candidate is promoted only when a deterministic rule parser later
// reproduces the same project+method+URL (see EndpointRepo.UpsertEndpoint).
func (r *EndpointRepo) WriteJSEndpoints(ctx context.Context, projectID, runID string, endpoints []ai.JSEndpoint) (int, error) {
	if len(endpoints) == 0 {
		return 0, nil
	}
	var scanID, modelName, promptVersion string
	if strings.TrimSpace(runID) != "" {
		_ = r.db.QueryRowContext(ctx, `SELECT scan_id, model, prompt_version FROM ai_run WHERE id = ?`, runID).
			Scan(&scanID, &modelName, &promptVersion)
	}
	now := time.Now().UTC()
	written := 0
	for _, e := range endpoints {
		method := strings.ToUpper(strings.TrimSpace(e.Method))
		url := strings.TrimSpace(e.URL)
		if method == "" || url == "" {
			continue
		}
		params := make([]model.Param, 0, len(e.Params))
		for _, p := range e.Params {
			if strings.TrimSpace(p.Name) == "" {
				continue
			}
			params = append(params, model.Param{Name: p.Name, In: p.In, Type: p.Type})
		}
		confidence := e.Confidence
		if confidence != ai.ConfidenceWeak {
			confidence = ai.ConfidenceCandidate
		}
		_, err := r.db.ExecContext(ctx, `
INSERT INTO ai_endpoint_candidate (id, project_id, run_id, scan_id, method, url, params, auth_required, confidence, source, from_url, evidence_refs, model, prompt_version, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'ai', ?, ?, ?, ?, ?, ?)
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
			"aec_"+uuid.NewString(), projectID, runID, scanID, method, url, mustJSON(params), e.AuthRequired,
			confidence, e.From, mustJSON(e.EvidenceRefs), modelName, promptVersion, formatTime(now), formatTime(now))
		if err != nil {
			return written, err
		}
		written++
	}
	return written, nil
}

var _ ai.JSEndpointSink = (*EndpointRepo)(nil)
