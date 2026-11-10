-- +goose Up
-- Bounded, approval-gated AI recon. Scanner facts remain in the existing
-- scan/stage/job/asset tables; these rows contain only AI orchestration state.
ALTER TABLE ai_run ADD COLUMN mode TEXT NOT NULL DEFAULT 'analyze';
ALTER TABLE ai_run ADD COLUMN action_round INTEGER NOT NULL DEFAULT 0;
ALTER TABLE ai_run ADD COLUMN summary TEXT NOT NULL DEFAULT '';

CREATE TABLE ai_action (
    id TEXT PRIMARY KEY,
    run_id TEXT NOT NULL REFERENCES ai_run(id) ON DELETE CASCADE,
    project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
    round INTEGER NOT NULL,
    capability TEXT NOT NULL,
    targets TEXT NOT NULL,
    rate TEXT NOT NULL,
    reason TEXT NOT NULL,
    evidence_refs TEXT NOT NULL,
    status TEXT NOT NULL,
    recon_run_id TEXT NOT NULL DEFAULT '',
    result_summary TEXT NOT NULL DEFAULT '{}',
    error TEXT NOT NULL DEFAULT '',
    dedupe_key TEXT NOT NULL,
    interrupt_id TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    decided_at TEXT,
    finished_at TEXT
);
CREATE INDEX ai_action_run_created ON ai_action(run_id, created_at);
CREATE INDEX ai_action_project_status ON ai_action(project_id, status);
CREATE INDEX ai_action_recon_run ON ai_action(recon_run_id) WHERE recon_run_id <> '';
CREATE UNIQUE INDEX ai_action_dedupe ON ai_action(project_id, dedupe_key);

CREATE TABLE ai_checkpoint (
    id TEXT PRIMARY KEY REFERENCES ai_run(id) ON DELETE CASCADE,
    payload BLOB NOT NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE INDEX ai_checkpoint_updated ON ai_checkpoint(updated_at);

-- +goose Down
DROP TABLE IF EXISTS ai_checkpoint;
DROP TABLE IF EXISTS ai_action;
-- SQLite cannot drop columns portably; AI assist is optional and the additive
-- run columns are intentionally retained on rollback of this migration.
