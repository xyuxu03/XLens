-- +goose Up
-- AI ownership, optimistic concurrency, complete-input cache keys and candidate
-- observation history. Existing global chat rows are deliberately quarantined:
-- without a recorded owner they must not become visible to an arbitrary user.
ALTER TABLE ai_run ADD COLUMN version INTEGER NOT NULL DEFAULT 0;
ALTER TABLE ai_run ADD COLUMN user_id TEXT NOT NULL DEFAULT '';
ALTER TABLE ai_run ADD COLUMN token_usage_source TEXT NOT NULL DEFAULT '';

ALTER TABLE ai_action ADD COLUMN version INTEGER NOT NULL DEFAULT 0;
ALTER TABLE ai_action ADD COLUMN user_id TEXT NOT NULL DEFAULT '';
ALTER TABLE ai_action ADD COLUMN tool_name TEXT NOT NULL DEFAULT '';
ALTER TABLE ai_action ADD COLUMN tool_args TEXT NOT NULL DEFAULT '{}';
ALTER TABLE ai_action ADD COLUMN preview TEXT NOT NULL DEFAULT '{}';

ALTER TABLE ai_chat_message ADD COLUMN user_id TEXT NOT NULL DEFAULT '';
ALTER TABLE ai_chat_message ADD COLUMN project_id TEXT NOT NULL DEFAULT '';
DROP INDEX ai_chat_message_conv;
CREATE INDEX ai_chat_message_owner_conv ON ai_chat_message(user_id, project_id, conversation_id, created_at, id);
DROP INDEX ai_insight_cache;
CREATE UNIQUE INDEX ai_insight_cache ON ai_insight(project_id, asset_id, kind, evidence_hash, provider, model, prompt_version);

ALTER TABLE ai_endpoint_candidate ADD COLUMN verification TEXT NOT NULL DEFAULT '';
CREATE TABLE ai_endpoint_candidate_observation (
    candidate_id TEXT NOT NULL REFERENCES ai_endpoint_candidate(id) ON DELETE CASCADE,
    run_id TEXT NOT NULL REFERENCES ai_run(id) ON DELETE CASCADE,
    scan_id TEXT NOT NULL DEFAULT '',
    evidence_refs TEXT NOT NULL DEFAULT '[]',
    evidence_hash TEXT NOT NULL,
    params TEXT NOT NULL DEFAULT '[]',
    from_url TEXT NOT NULL DEFAULT '',
    model TEXT NOT NULL DEFAULT '',
    prompt_version TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    PRIMARY KEY (candidate_id, run_id)
);
CREATE INDEX ai_endpoint_observation_run ON ai_endpoint_candidate_observation(run_id);
CREATE INDEX ai_endpoint_observation_evidence ON ai_endpoint_candidate_observation(candidate_id, evidence_hash);

-- +goose Down
DROP TABLE IF EXISTS ai_endpoint_candidate_observation;
-- SQLite cannot drop columns portably. The additive ownership/version columns
-- are intentionally retained on rollback. Do not recreate the old cache key:
-- doing so could fail after legitimate equal inputs in different projects.
