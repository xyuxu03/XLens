-- +goose Up
-- Periodic scan schedules (M11): project + scan spec + targets + cron.
CREATE TABLE scan_schedule (
    id TEXT PRIMARY KEY,
    seq INTEGER NOT NULL UNIQUE,
    name TEXT NOT NULL,
    project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
    strategy TEXT NOT NULL DEFAULT '',
    pipeline TEXT NOT NULL DEFAULT '',
    preset TEXT NOT NULL DEFAULT 'normal',
    targets TEXT NOT NULL DEFAULT '[]',
    cron TEXT NOT NULL,
    enabled INTEGER NOT NULL DEFAULT 1,
    created_by TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    last_run_at TEXT,
    next_run_at TEXT,
    last_scan_id TEXT NOT NULL DEFAULT '',
    run_count INTEGER NOT NULL DEFAULT 0,
    last_error TEXT NOT NULL DEFAULT ''
);
CREATE INDEX scan_schedule_project ON scan_schedule(project_id);
CREATE INDEX scan_schedule_due ON scan_schedule(enabled, next_run_at);

-- +goose Down
DROP TABLE scan_schedule;
