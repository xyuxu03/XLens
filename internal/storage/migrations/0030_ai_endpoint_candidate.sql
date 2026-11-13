-- +goose Up
-- AI-inferred endpoint candidates. AI never writes the canonical endpoint
-- table: candidates stay here until a deterministic rule parser reproduces the
-- same project+method+URL from the same evidence, at which point
-- endpoint_candidate.promoted_endpoint_id is set by EndpointRepo.UpsertEndpoint.
CREATE TABLE ai_endpoint_candidate (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
    run_id TEXT NOT NULL DEFAULT '',
    scan_id TEXT NOT NULL DEFAULT '',
    method TEXT NOT NULL,
    url TEXT NOT NULL,
    params TEXT NOT NULL DEFAULT '[]',
    auth_required INTEGER NOT NULL DEFAULT 0,
    confidence TEXT NOT NULL DEFAULT 'candidate',
    source TEXT NOT NULL DEFAULT 'ai',
    from_url TEXT NOT NULL DEFAULT '',
    evidence_refs TEXT NOT NULL DEFAULT '[]',
    model TEXT NOT NULL DEFAULT '',
    prompt_version TEXT NOT NULL DEFAULT '',
    promoted_endpoint_id TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE UNIQUE INDEX ai_endpoint_candidate_unique ON ai_endpoint_candidate(project_id, method, url);
CREATE INDEX ai_endpoint_candidate_run ON ai_endpoint_candidate(run_id);
CREATE INDEX ai_endpoint_candidate_project ON ai_endpoint_candidate(project_id, created_at DESC);

-- +goose Down
DROP TABLE IF EXISTS ai_endpoint_candidate;
