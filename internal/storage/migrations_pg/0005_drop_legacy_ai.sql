-- +goose Up
-- Remove the legacy AI schema. Keep this as a separate migration so databases
-- that already applied 0001 discard the old tables without rewriting history.
-- Children are dropped before their referenced candidate/insight/run tables.
DROP TABLE IF EXISTS ai_endpoint_candidate_observation;
DROP TABLE IF EXISTS ai_endpoint_candidate;
DROP TABLE IF EXISTS ai_action;
DROP TABLE IF EXISTS ai_checkpoint;
DROP TABLE IF EXISTS ai_chat_message;
DROP TABLE IF EXISTS ai_insight;
DROP TABLE IF EXISTS ai_run;

-- +goose Down
-- The removed schema and its data are intentionally not restored.
SELECT 1;
