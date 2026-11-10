-- +goose Up
ALTER TABLE scan ADD COLUMN schedule_id TEXT NOT NULL DEFAULT '';
CREATE INDEX scan_schedule_id ON scan(schedule_id);
CREATE TABLE asset_change (
  id TEXT PRIMARY KEY,
  project_id TEXT NOT NULL,
  schedule_id TEXT NOT NULL,
  scan_id TEXT NOT NULL,
  asset_type TEXT NOT NULL,
  asset_key TEXT NOT NULL,
  change_type TEXT NOT NULL,
  diff_json TEXT,
  created_at TEXT NOT NULL,
  UNIQUE(schedule_id, scan_id, asset_type, asset_key, change_type)
);
CREATE INDEX asset_change_schedule ON asset_change(schedule_id, created_at);
CREATE INDEX asset_change_scan ON asset_change(scan_id);

-- +goose Down
DROP INDEX IF EXISTS asset_change_scan;
DROP INDEX IF EXISTS asset_change_schedule;
DROP TABLE IF EXISTS asset_change;
DROP INDEX IF EXISTS scan_schedule_id;
-- SQLite does not support DROP COLUMN on older versions; schedule_id is retained.
