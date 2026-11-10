-- +goose Up
-- Optional AI exposure analysis. Kept separate from scan/job/batch facts.
CREATE TABLE ai_run (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
    scan_id TEXT NOT NULL DEFAULT '',
    asset_id TEXT NOT NULL DEFAULT '',
    kind TEXT NOT NULL,
    status TEXT NOT NULL,
    provider TEXT NOT NULL,
    model TEXT NOT NULL,
    prompt_version TEXT NOT NULL,
    model_calls INTEGER NOT NULL DEFAULT 0,
    input_tokens INTEGER NOT NULL DEFAULT 0,
    output_tokens INTEGER NOT NULL DEFAULT 0,
    cache_hit INTEGER NOT NULL DEFAULT 0,
    error TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    started_at TEXT,
    finished_at TEXT
);
CREATE INDEX ai_run_project_created ON ai_run(project_id, created_at DESC);
CREATE INDEX ai_run_asset_created ON ai_run(asset_id, created_at DESC);

CREATE TABLE ai_insight (
    id TEXT PRIMARY KEY,
    run_id TEXT NOT NULL REFERENCES ai_run(id) ON DELETE CASCADE,
    project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
    asset_id TEXT NOT NULL DEFAULT '',
    kind TEXT NOT NULL,
    summary TEXT NOT NULL,
    labels TEXT NOT NULL DEFAULT '[]',
    confidence TEXT NOT NULL,
    verification TEXT NOT NULL,
    evidence_refs TEXT NOT NULL DEFAULT '[]',
    payload TEXT NOT NULL DEFAULT '{}',
    provider TEXT NOT NULL,
    model TEXT NOT NULL,
    prompt_version TEXT NOT NULL,
    evidence_hash TEXT NOT NULL,
    created_at TEXT NOT NULL
);
CREATE INDEX ai_insight_project_created ON ai_insight(project_id, created_at DESC);
CREATE INDEX ai_insight_asset_created ON ai_insight(asset_id, created_at DESC);
CREATE UNIQUE INDEX ai_insight_cache ON ai_insight(asset_id, kind, evidence_hash, provider, model, prompt_version);

-- +goose Down
DROP TABLE IF EXISTS ai_insight;
DROP TABLE IF EXISTS ai_run;
