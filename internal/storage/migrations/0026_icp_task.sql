-- +goose Up
CREATE TABLE icp_task (
  id TEXT PRIMARY KEY,
  seq INTEGER NOT NULL,
  project_id TEXT NOT NULL DEFAULT '',
  name TEXT NOT NULL DEFAULT '',
  query TEXT NOT NULL,
  query_type TEXT NOT NULL DEFAULT 'web',
  status TEXT NOT NULL,
  total INTEGER NOT NULL DEFAULT 0,
  record_count INTEGER NOT NULL DEFAULT 0,
  pages INTEGER NOT NULL DEFAULT 0,
  max_pages INTEGER NOT NULL DEFAULT 10,
  error TEXT NOT NULL DEFAULT '',
  records_json TEXT NOT NULL DEFAULT '[]',
  created_at TEXT NOT NULL,
  started_at TEXT,
  finished_at TEXT
);
CREATE INDEX icp_task_seq ON icp_task(seq);
CREATE INDEX icp_task_status ON icp_task(status);

-- +goose Down
DROP INDEX IF EXISTS icp_task_status;
DROP INDEX IF EXISTS icp_task_seq;
DROP TABLE IF EXISTS icp_task;
