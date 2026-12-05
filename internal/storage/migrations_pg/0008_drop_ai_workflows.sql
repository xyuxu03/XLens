-- +goose Up
-- Remove the AI workflow accounting schema introduced by 0006. The AI
-- workflow feature is gone from the product; scanning, asset, MCP and all
-- other storage are untouched. 0006 itself stays as migration history so
-- databases that already applied it converge through this migration.
--
-- Children are dropped before the run table they reference (FK-safe order):
-- insight and action both hold a FK to ai_workflow_run, so they go first.
-- Every statement is idempotent so fresh databases apply it cleanly too.
DROP TABLE IF EXISTS ai_workflow_insight;
DROP TABLE IF EXISTS ai_workflow_action;
DROP TABLE IF EXISTS ai_workflow_run;

-- Drop the AI runtime configuration row the former service layer wrote into
-- the shared settings KV store (settings(key, value) from 0001_init.sql).
DELETE FROM settings WHERE key = 'ai.runtime';

-- +goose Down
-- The removed schema, its data and the ai.runtime setting are intentionally
-- not restored; 0006 remains only as migration history.
SELECT 1;
