package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/xyuxu/xlens/internal/ai"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

// WriteJSEndpoints implements ai.JSEndpointSink. Candidate observations retain
// each Run's evidence; the stable candidate row retains its first attribution.
func (r *EndpointRepo) WriteJSEndpoints(ctx context.Context, projectID, runID string, endpoints []ai.JSEndpoint) (int, error) {
	run := &ai.Run{ID: strings.TrimSpace(runID), ProjectID: projectID}
	if run.ID != "" {
		if err := r.db.QueryRowContext(ctx, `SELECT scan_id, model, prompt_version FROM ai_run WHERE id = ?`, run.ID).
			Scan(&run.ScanID, &run.Model, &run.PromptVersion); err != nil {
			return 0, fmt.Errorf("load ai run for endpoint candidates: %w", err)
		}
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	written, err := writeJSEndpointsTx(ctx, tx, run, endpoints)
	if err != nil {
		return written, err
	}
	return written, tx.Commit()
}

type candidateExecer interface {
	sqlExecer
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func writeJSEndpointsTx(ctx context.Context, tx candidateExecer, run *ai.Run, endpoints []ai.JSEndpoint) (int, error) {
	now := time.Now().UTC()
	written := 0
	for _, endpoint := range endpoints {
		method := strings.ToUpper(strings.TrimSpace(endpoint.Method))
		if !validCandidateMethod(method) {
			continue
		}
		normalizedURL, ok := ai.NormalizeEndpointURL(endpoint.URL)
		if !ok {
			continue
		}
		params := make([]model.Param, 0, len(endpoint.Params))
		for _, param := range endpoint.Params {
			name := strings.TrimSpace(param.Name)
			location := strings.ToLower(strings.TrimSpace(param.In))
			if name == "" || !validCandidateParamLocation(location) {
				continue
			}
			params = append(params, model.Param{Name: name, In: location, Type: strings.TrimSpace(param.Type)})
		}
		confidence := strings.ToLower(strings.TrimSpace(endpoint.Confidence))
		if confidence != ai.ConfidenceCandidate && confidence != ai.ConfidenceWeak {
			confidence = ai.ConfidenceWeak
		}
		refs := ai.RedactStrings(endpoint.EvidenceRefs)
		fromURL := ai.RedactURL(endpoint.From)
		if normalizedFrom, valid := ai.NormalizeEndpointURL(fromURL); valid {
			fromURL = normalizedFrom
		}
		candidateID := "aec_" + uuid.NewString()
		_, err := tx.ExecContext(ctx, `
INSERT INTO ai_endpoint_candidate (id, project_id, run_id, scan_id, method, url, params, auth_required,
 confidence, source, from_url, evidence_refs, model, prompt_version, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'agent', ?, ?, ?, ?, ?, ?)
ON CONFLICT (project_id, method, url) DO UPDATE SET
    params = CASE WHEN CAST(ai_endpoint_candidate.params AS TEXT) = '[]' THEN excluded.params ELSE ai_endpoint_candidate.params END,
    auth_required = CASE WHEN ai_endpoint_candidate.auth_required = 1 THEN 1 ELSE excluded.auth_required END,
    confidence = CASE WHEN ai_endpoint_candidate.confidence = 'weak' THEN excluded.confidence ELSE ai_endpoint_candidate.confidence END,
    updated_at = excluded.updated_at`,
			candidateID, run.ProjectID, run.ID, run.ScanID, method, normalizedURL, mustJSON(params), endpoint.AuthRequired,
			confidence, fromURL, mustJSON(refs), run.Model, run.PromptVersion, formatTime(now), formatTime(now))
		if err != nil {
			return written, err
		}
		if err := tx.QueryRowContext(ctx, `SELECT id FROM ai_endpoint_candidate WHERE project_id=? AND method=? AND url=?`,
			run.ProjectID, method, normalizedURL).Scan(&candidateID); err != nil {
			return written, err
		}
		if run.ID != "" {
			evidenceHash := candidateEvidenceHash(refs, fromURL)
			if _, err := tx.ExecContext(ctx, `
INSERT INTO ai_endpoint_candidate_observation
 (candidate_id, run_id, scan_id, evidence_refs, evidence_hash, params, from_url, model, prompt_version, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(candidate_id, run_id) DO NOTHING`,
				candidateID, run.ID, run.ScanID, mustJSON(refs), evidenceHash, mustJSON(params), fromURL,
				run.Model, run.PromptVersion, formatTime(now)); err != nil {
				return written, err
			}
		}
		written++
	}
	return written, nil
}

func validCandidateMethod(method string) bool {
	switch method {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS":
		return true
	default:
		return false
	}
}

func validCandidateParamLocation(location string) bool {
	switch location {
	case "query", "path", "body", "header":
		return true
	default:
		return false
	}
}

func candidateEvidenceHash(refs []string, fromURL string) string {
	raw, _ := jsonMarshalEvidence(refs, fromURL)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func jsonMarshalEvidence(refs []string, fromURL string) ([]byte, error) {
	return json.Marshal(struct {
		Refs []string `json:"refs"`
		From string   `json:"from"`
	}{Refs: refs, From: fromURL})
}

func (r *EndpointRepo) AtomicJSEndpointSink() {}

var _ ai.AtomicJSEndpointSink = (*EndpointRepo)(nil)
