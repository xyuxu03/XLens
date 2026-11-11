package storage

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/xyuxu/xlens/internal/ai"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

// WriteJSEndpoints implements ai.JSEndpointSink. It maps AI-derived endpoint
// candidates onto canonical endpoint rows with source "ai" and confidence
// "candidate"/"weak". The upsert confidence ladder keeps stronger evidence
// (openapi/graphql) intact, so AI can only enrich an endpoint, never downgrade
// or overwrite it.
func (r *EndpointRepo) WriteJSEndpoints(ctx context.Context, projectID string, endpoints []ai.JSEndpoint) (int, error) {
	if len(endpoints) == 0 {
		return 0, nil
	}
	now := time.Now().UTC()
	written := 0
	for _, e := range endpoints {
		method := strings.ToUpper(strings.TrimSpace(e.Method))
		if method == "" || strings.TrimSpace(e.URL) == "" {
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
		ep := &model.Endpoint{
			ID: uuid.NewString(), ProjectID: projectID, Method: method, URL: e.URL,
			Params: params, AuthRequired: e.AuthRequired, Source: "ai", Confidence: confidence,
			From: e.From, FirstSeen: now, LastSeen: now,
		}
		if err := r.UpsertEndpoint(ctx, ep); err != nil {
			return written, err
		}
		written++
	}
	return written, nil
}

var _ ai.JSEndpointSink = (*EndpointRepo)(nil)
