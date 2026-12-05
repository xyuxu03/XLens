-- +goose Up
-- Durable AI workflow accounting.
--
-- These tables intentionally do not resurrect the legacy AI schema: no
-- checkpoint, chat, endpoint-candidate or runtime state is persisted here.
-- They store only the bounded planner metadata defined by internal/ai: Run,
-- Action and Insight.

CREATE TABLE ai_workflow_run (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
    scan_id TEXT NOT NULL DEFAULT '',
    asset_id TEXT NOT NULL DEFAULT '',
    kind TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'running',
    model TEXT NOT NULL DEFAULT '',
    prompt_version TEXT NOT NULL DEFAULT '',
    summary TEXT NOT NULL DEFAULT '',
    model_calls INTEGER NOT NULL DEFAULT 0,
    input_tokens INTEGER NOT NULL DEFAULT 0,
    output_tokens INTEGER NOT NULL DEFAULT 0,
    error TEXT NOT NULL DEFAULT '',
    trigger_key TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL,
    started_at TIMESTAMPTZ,
    finished_at TIMESTAMPTZ
);
-- Automated triggers are idempotent per project; manual runs have no trigger
-- key and never conflict with each other.
CREATE UNIQUE INDEX ai_workflow_run_trigger
    ON ai_workflow_run(project_id, trigger_key)
    WHERE trigger_key <> '';
CREATE INDEX ai_workflow_run_project_created
    ON ai_workflow_run(project_id, created_at DESC, id);
CREATE INDEX ai_workflow_run_scan ON ai_workflow_run(scan_id) WHERE scan_id <> '';
CREATE INDEX ai_workflow_run_asset ON ai_workflow_run(asset_id) WHERE asset_id <> '';
CREATE INDEX ai_workflow_run_status ON ai_workflow_run(project_id, status, created_at DESC);

-- scan_id/asset_id deliberately carry no foreign key: the model treats both
-- as optional provenance strings, and a scan/asset lifecycle must not delete
-- accounting history that is project-owned.
CREATE TABLE ai_workflow_action (
    id TEXT PRIMARY KEY,
    run_id TEXT NOT NULL REFERENCES ai_workflow_run(id) ON DELETE CASCADE,
    project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
    candidate_id TEXT NOT NULL DEFAULT '',
    pipeline TEXT NOT NULL DEFAULT '',
    targets JSONB NOT NULL DEFAULT '[]'::jsonb,
    preset TEXT NOT NULL DEFAULT '',
    reason TEXT NOT NULL DEFAULT '',
    confidence DOUBLE PRECISION NOT NULL DEFAULT 0,
    status TEXT NOT NULL DEFAULT 'pending',
    scan_id TEXT NOT NULL DEFAULT '',
    dedupe_key TEXT NOT NULL DEFAULT '',
    error TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL,
    started_at TIMESTAMPTZ,
    finished_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX ai_workflow_action_dedupe
    ON ai_workflow_action(project_id, dedupe_key)
    WHERE dedupe_key <> '';
CREATE INDEX ai_workflow_action_run
    ON ai_workflow_action(run_id, created_at, id);
CREATE INDEX ai_workflow_action_project_status
    ON ai_workflow_action(project_id, status, created_at DESC, id);
CREATE INDEX ai_workflow_action_scan ON ai_workflow_action(scan_id) WHERE scan_id <> '';

CREATE TABLE ai_workflow_insight (
    id TEXT PRIMARY KEY,
    run_id TEXT NOT NULL REFERENCES ai_workflow_run(id) ON DELETE CASCADE,
    project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
    scan_id TEXT NOT NULL DEFAULT '',
    asset_id TEXT NOT NULL DEFAULT '',
    kind TEXT NOT NULL DEFAULT '',
    summary TEXT NOT NULL DEFAULT '',
    labels JSONB NOT NULL DEFAULT '[]'::jsonb,
    confidence DOUBLE PRECISION NOT NULL DEFAULT 0,
    verification TEXT NOT NULL DEFAULT '',
    evidence_refs JSONB NOT NULL DEFAULT '[]'::jsonb,
    payload JSONB NOT NULL DEFAULT '{}'::jsonb,
    evidence_hash TEXT NOT NULL DEFAULT '',
    model TEXT NOT NULL DEFAULT '',
    prompt_version TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL
);
CREATE UNIQUE INDEX ai_workflow_insight_cache
    ON ai_workflow_insight(project_id, asset_id, kind, evidence_hash, model, prompt_version);
CREATE INDEX ai_workflow_insight_run
    ON ai_workflow_insight(run_id, created_at, id);
CREATE INDEX ai_workflow_insight_project_created
    ON ai_workflow_insight(project_id, created_at DESC, id);
CREATE INDEX ai_workflow_insight_scan ON ai_workflow_insight(scan_id) WHERE scan_id <> '';
CREATE INDEX ai_workflow_insight_asset ON ai_workflow_insight(asset_id) WHERE asset_id <> '';

-- +goose Down
DROP TABLE IF EXISTS ai_workflow_insight;
DROP TABLE IF EXISTS ai_workflow_action;
DROP TABLE IF EXISTS ai_workflow_run;
