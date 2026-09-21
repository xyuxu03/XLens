-- +goose Up
-- Jobs carry their stage's policy snapshot (execution + proxy, ADR 0008) so
-- the worker plane can wire per-job engine options without a store lookup.
ALTER TABLE job ADD COLUMN policy TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE job DROP COLUMN policy;
