-- +goose Up
CREATE TABLE project (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,
    scope_domains JSONB NOT NULL DEFAULT '[]',
    scope_cidrs JSONB NOT NULL DEFAULT '[]',
    config JSONB NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL
);

CREATE TABLE asset (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
    type TEXT NOT NULL,
    value TEXT NOT NULL,
    attrs JSONB NOT NULL DEFAULT '{}',
    tags TEXT[] NOT NULL DEFAULT '{}',
    source TEXT NOT NULL DEFAULT '',
    source_task_id TEXT NOT NULL DEFAULT '',
    first_seen TIMESTAMPTZ NOT NULL,
    last_seen TIMESTAMPTZ NOT NULL
);
CREATE UNIQUE INDEX asset_unique ON asset(project_id, type, value);
CREATE INDEX asset_project_type ON asset(project_id, type);
CREATE INDEX asset_source_task ON asset(source_task_id) WHERE source_task_id <> '';

CREATE TABLE edge (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
    src_id TEXT NOT NULL,
    dst_id TEXT NOT NULL,
    relation TEXT NOT NULL,
    attrs JSONB NOT NULL DEFAULT '{}',
    first_seen TIMESTAMPTZ NOT NULL,
    last_seen TIMESTAMPTZ NOT NULL
);
CREATE INDEX edge_src ON edge(src_id);
CREATE INDEX edge_dst ON edge(dst_id);

CREATE TABLE task (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
    kind TEXT NOT NULL,
    params JSONB NOT NULL DEFAULT '{}',
    status TEXT NOT NULL,
    partial_ok BOOLEAN NOT NULL DEFAULT FALSE,
    error TEXT NOT NULL DEFAULT '',
    total_jobs INT NOT NULL DEFAULT 0,
    done_jobs INT NOT NULL DEFAULT 0,
    failed_jobs INT NOT NULL DEFAULT 0,
    cancelled_jobs INT NOT NULL DEFAULT 0,
    findings INT NOT NULL DEFAULT 0,
    stats JSONB NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL,
    started_at TIMESTAMPTZ,
    finished_at TIMESTAMPTZ
);
CREATE INDEX task_project ON task(project_id, created_at DESC);
CREATE INDEX task_status_active ON task(status) WHERE status IN ('pending', 'planning', 'running', 'cancelling');

CREATE TABLE job (
    id TEXT PRIMARY KEY,
    task_id TEXT NOT NULL REFERENCES task(id) ON DELETE CASCADE,
    capability TEXT NOT NULL,
    params JSONB NOT NULL DEFAULT '{}',
    input_refs JSONB NOT NULL DEFAULT '[]',
    status TEXT NOT NULL,
    attempt INT NOT NULL DEFAULT 0,
    max_attempts INT NOT NULL DEFAULT 1,
    error TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL,
    started_at TIMESTAMPTZ,
    finished_at TIMESTAMPTZ
);
CREATE INDEX job_task ON job(task_id);

CREATE TABLE task_finding (
    task_id TEXT NOT NULL,
    asset_id TEXT NOT NULL,
    first_seen TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (task_id, asset_id)
);
CREATE INDEX task_finding_asset ON task_finding(asset_id);

-- +goose Down
DROP TABLE task_finding;
DROP TABLE job;
DROP TABLE task;
DROP TABLE edge;
DROP TABLE asset;
DROP TABLE project;
