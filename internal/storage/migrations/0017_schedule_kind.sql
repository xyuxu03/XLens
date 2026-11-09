-- +goose Up
-- ARL-compatible one-shot schedules and independently managed asset monitors.
-- Both still fire through the normal scan planner/scheduler path.
ALTER TABLE scan_schedule ADD COLUMN kind TEXT NOT NULL DEFAULT 'cron';
ALTER TABLE scan_schedule ADD COLUMN run_at TEXT;
CREATE INDEX IF NOT EXISTS scan_schedule_kind ON scan_schedule(kind, enabled);

-- +goose Down
-- SQLite columns are retained on downgrade; removing the index keeps this
-- migration additive and avoids destructive table rebuilds.
DROP INDEX IF EXISTS scan_schedule_kind;
