-- +goose Up
CREATE TABLE scan_batch (
  id TEXT PRIMARY KEY,
  seq INTEGER NOT NULL,
  project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  strategy TEXT NOT NULL,
  preset TEXT NOT NULL,
  params_json TEXT,
  override_json TEXT,
  status TEXT NOT NULL,
  target_count INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  finished_at TEXT
);
CREATE INDEX scan_batch_project_seq ON scan_batch(project_id, seq);
ALTER TABLE scan ADD COLUMN batch_id TEXT NOT NULL DEFAULT '';
CREATE INDEX scan_batch_id ON scan(batch_id);

-- +goose Down
DROP INDEX IF EXISTS scan_batch_id;
DROP INDEX IF EXISTS scan_batch_project_seq;
DROP TABLE IF EXISTS scan_batch;
-- SQLite does not support DROP COLUMN on older versions; batch_id is retained.
