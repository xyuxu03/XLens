-- +goose Up
CREATE TABLE intel_monitor (
  id TEXT PRIMARY KEY,
  seq INTEGER NOT NULL,
  name TEXT NOT NULL,
  kind TEXT NOT NULL,
  query TEXT NOT NULL,
  cron TEXT NOT NULL,
  enabled INTEGER NOT NULL DEFAULT 1,
  run_count INTEGER NOT NULL DEFAULT 0,
  last_run_at TEXT,
  next_run_at TEXT,
  last_error TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX intel_monitor_seq ON intel_monitor(seq);
CREATE INDEX intel_monitor_next ON intel_monitor(enabled, next_run_at);

CREATE TABLE intel_result (
  id TEXT PRIMARY KEY,
  monitor_id TEXT NOT NULL REFERENCES intel_monitor(id) ON DELETE CASCADE,
  kind TEXT NOT NULL,
  fingerprint TEXT NOT NULL,
  title TEXT NOT NULL,
  url TEXT NOT NULL DEFAULT '',
  severity TEXT NOT NULL DEFAULT '',
  description TEXT NOT NULL DEFAULT '',
  first_seen TEXT NOT NULL,
  last_seen TEXT NOT NULL,
  UNIQUE(monitor_id, fingerprint)
);
CREATE INDEX intel_result_monitor ON intel_result(monitor_id, last_seen);

CREATE TABLE intel_run (
  id TEXT PRIMARY KEY,
  monitor_id TEXT NOT NULL REFERENCES intel_monitor(id) ON DELETE CASCADE,
  status TEXT NOT NULL,
  total INTEGER NOT NULL DEFAULT 0,
  new_count INTEGER NOT NULL DEFAULT 0,
  error TEXT NOT NULL DEFAULT '',
  started_at TEXT NOT NULL,
  finished_at TEXT
);
CREATE INDEX intel_run_monitor ON intel_run(monitor_id, started_at);

-- +goose Down
DROP INDEX IF EXISTS intel_run_monitor;
DROP TABLE IF EXISTS intel_run;
DROP INDEX IF EXISTS intel_result_monitor;
DROP TABLE IF EXISTS intel_result;
DROP INDEX IF EXISTS intel_monitor_next;
DROP INDEX IF EXISTS intel_monitor_seq;
DROP TABLE IF EXISTS intel_monitor;
