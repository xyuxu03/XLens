-- +goose Up
-- Fixed recon recipes are an explicit, persisted execution mode. Existing
-- scans remain DAGs; stage ordinals make recipe order restart-safe.
ALTER TABLE scan ADD COLUMN execution_mode TEXT NOT NULL DEFAULT 'dag';
ALTER TABLE scan_stage ADD COLUMN ordinal INTEGER NOT NULL DEFAULT 0;
CREATE INDEX scan_stage_recipe_order ON scan_stage(scan_id, ordinal);

-- +goose Down
DROP INDEX IF EXISTS scan_stage_recipe_order;
ALTER TABLE scan_stage DROP COLUMN ordinal;
ALTER TABLE scan DROP COLUMN execution_mode;
