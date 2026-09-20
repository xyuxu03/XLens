-- +goose Up
-- XLens schema (Scanner Platform). See docs/architecture.md §14.

CREATE TABLE project (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,
    scope_domains JSONB NOT NULL DEFAULT '[]',
    scope_cidrs JSONB NOT NULL DEFAULT '[]',
    egress_policy JSONB NOT NULL DEFAULT '{}',
    config JSONB NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL
);

-- ---------------------------------------------------------------------------
-- Assets / edges
-- ---------------------------------------------------------------------------
CREATE TABLE asset (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
    type TEXT NOT NULL,
    value TEXT NOT NULL,
    attrs JSONB NOT NULL DEFAULT '{}',
    tags TEXT[] NOT NULL DEFAULT '{}',
    source TEXT NOT NULL DEFAULT '',
    source_scan_id TEXT NOT NULL DEFAULT '',
    first_seen TIMESTAMPTZ NOT NULL,
    last_seen TIMESTAMPTZ NOT NULL
);
CREATE UNIQUE INDEX asset_unique ON asset(project_id, type, value);
CREATE INDEX asset_project_type ON asset(project_id, type);
CREATE INDEX asset_source_scan ON asset(source_scan_id) WHERE source_scan_id <> '';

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

CREATE TABLE endpoint (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
    method TEXT NOT NULL,
    url TEXT NOT NULL,
    params JSONB NOT NULL DEFAULT '[]',
    content_type TEXT NOT NULL DEFAULT '',
    status_code INT NOT NULL DEFAULT 0,
    source TEXT NOT NULL DEFAULT '',
    confidence TEXT NOT NULL DEFAULT 'candidate',
    first_seen TIMESTAMPTZ NOT NULL,
    last_seen TIMESTAMPTZ NOT NULL
);
CREATE UNIQUE INDEX endpoint_unique ON endpoint(project_id, method, url);
CREATE INDEX endpoint_project ON endpoint(project_id, url);

-- ---------------------------------------------------------------------------
-- Targets
-- ---------------------------------------------------------------------------
CREATE TABLE target_set (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    origin TEXT NOT NULL,
    count INT NOT NULL DEFAULT 0,
    by_type JSONB NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX target_set_project ON target_set(project_id, created_at DESC);

CREATE TABLE target (
    id TEXT PRIMARY KEY,
    target_set_id TEXT NOT NULL REFERENCES target_set(id) ON DELETE CASCADE,
    seq BIGINT NOT NULL,
    type TEXT NOT NULL,
    value TEXT NOT NULL,
    state TEXT NOT NULL DEFAULT 'pending',
    expanded_from TEXT NOT NULL DEFAULT ''
);
CREATE INDEX target_set_seq ON target(target_set_id, seq);

-- ---------------------------------------------------------------------------
-- Scans
-- ---------------------------------------------------------------------------
CREATE TABLE scan_policy (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    preset TEXT NOT NULL DEFAULT 'normal',
    spec JSONB NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL,
    UNIQUE (project_id, name)
);

CREATE TABLE scan (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
    target_set_id TEXT NOT NULL REFERENCES target_set(id) ON DELETE CASCADE,
    pipeline TEXT NOT NULL,
    policy_snapshot JSONB NOT NULL DEFAULT '{}',
    status TEXT NOT NULL,
    progress JSONB NOT NULL DEFAULT '{}',
    stats JSONB NOT NULL DEFAULT '{}',
    error TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL,
    started_at TIMESTAMPTZ,
    finished_at TIMESTAMPTZ
);
CREATE INDEX scan_project ON scan(project_id, created_at DESC);
CREATE INDEX scan_status_active ON scan(status) WHERE status IN ('pending', 'running', 'pausing', 'cancelling');

CREATE TABLE scan_stage (
    id TEXT PRIMARY KEY,
    scan_id TEXT NOT NULL REFERENCES scan(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    capability TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending',
    round INT NOT NULL DEFAULT 0,
    deps JSONB NOT NULL DEFAULT '[]',
    optional BOOLEAN NOT NULL DEFAULT FALSE,
    batch INT NOT NULL DEFAULT 0,
    policy_snapshot JSONB NOT NULL DEFAULT '{}',
    total_jobs INT NOT NULL DEFAULT 0,
    done_jobs INT NOT NULL DEFAULT 0,
    failed_jobs INT NOT NULL DEFAULT 0,
    findings INT NOT NULL DEFAULT 0,
    budget_used INT NOT NULL DEFAULT 0,
    error TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL,
    started_at TIMESTAMPTZ,
    finished_at TIMESTAMPTZ,
    UNIQUE (scan_id, name)
);
CREATE INDEX scan_stage_scan ON scan_stage(scan_id);

-- Durable job queue. Jobs are leased by workers; reaper requeues expired leases.
CREATE TABLE job (
    id TEXT PRIMARY KEY,
    scan_id TEXT NOT NULL REFERENCES scan(id) ON DELETE CASCADE,
    stage_id TEXT NOT NULL REFERENCES scan_stage(id) ON DELETE CASCADE,
    capability TEXT NOT NULL,
    input_kind TEXT NOT NULL DEFAULT '',
    inputs JSONB NOT NULL DEFAULT '[]',
    dedup_key TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'queued',
    attempt INT NOT NULL DEFAULT 0,
    max_attempts INT NOT NULL DEFAULT 1,
    error TEXT NOT NULL DEFAULT '',
    lease_owner TEXT NOT NULL DEFAULT '',
    lease_expires_at TIMESTAMPTZ,
    heartbeat_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL,
    started_at TIMESTAMPTZ,
    finished_at TIMESTAMPTZ
);
-- Idempotent enqueue: a stage can materialize a given chunk at most once.
CREATE UNIQUE INDEX job_dedup ON job(stage_id, dedup_key) WHERE dedup_key <> '';
CREATE INDEX job_queue ON job(capability, created_at) WHERE status = 'queued';
CREATE INDEX job_lease ON job(lease_expires_at) WHERE status IN ('leased', 'running');
CREATE INDEX job_stage ON job(stage_id);
CREATE INDEX job_scan ON job(scan_id);

-- ---------------------------------------------------------------------------
-- Observations / events
-- ---------------------------------------------------------------------------
CREATE TABLE observation (
    id TEXT PRIMARY KEY,
    scan_id TEXT NOT NULL REFERENCES scan(id) ON DELETE CASCADE,
    stage_id TEXT NOT NULL,
    capability TEXT NOT NULL,
    subject_type TEXT NOT NULL,
    subject_value TEXT NOT NULL,
    state TEXT NOT NULL,
    attrs JSONB NOT NULL DEFAULT '{}',
    observed_at TIMESTAMPTZ NOT NULL
);
-- Idempotent under lease redelivery; stores the latest observation per state.
CREATE UNIQUE INDEX observation_dedup
    ON observation(scan_id, stage_id, subject_type, subject_value, state);
CREATE INDEX observation_subject ON observation(subject_type, subject_value, observed_at DESC);
CREATE INDEX observation_scan ON observation(scan_id, observed_at);

CREATE TABLE scan_event (
    seq BIGSERIAL PRIMARY KEY,
    scan_id TEXT NOT NULL REFERENCES scan(id) ON DELETE CASCADE,
    type TEXT NOT NULL,
    payload JSONB NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX scan_event_scan ON scan_event(scan_id, seq);

-- +goose Down
DROP TABLE scan_event;
DROP TABLE observation;
DROP TABLE job;
DROP TABLE scan_stage;
DROP TABLE scan;
DROP TABLE scan_policy;
DROP TABLE target;
DROP TABLE target_set;
DROP TABLE endpoint;
DROP TABLE edge;
DROP TABLE asset;
DROP TABLE project;
