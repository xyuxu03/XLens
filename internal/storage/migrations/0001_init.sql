-- +goose Up
-- XLens schema (Scanner Platform, SQLite — the single storage engine, ADR 0007).
-- Conventions: JSON payloads and string arrays are TEXT (JSON documents);
-- timestamps are TEXT (RFC3339Nano, UTC-normalized by the Go layer).

CREATE TABLE project (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,
    scope_domains TEXT NOT NULL DEFAULT '[]',
    scope_cidrs TEXT NOT NULL DEFAULT '[]',
    egress_policy TEXT NOT NULL DEFAULT '{}',
    config TEXT NOT NULL DEFAULT '{}',
    created_at TEXT NOT NULL
);

-- ---------------------------------------------------------------------------
-- Assets / edges
-- ---------------------------------------------------------------------------
CREATE TABLE asset (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
    type TEXT NOT NULL,
    value TEXT NOT NULL,
    attrs TEXT NOT NULL DEFAULT '{}',
    tags TEXT NOT NULL DEFAULT '[]',      -- JSON string array
    source TEXT NOT NULL DEFAULT '',
    source_scan_id TEXT NOT NULL DEFAULT '',
    first_seen TEXT NOT NULL,
    last_seen TEXT NOT NULL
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
    attrs TEXT NOT NULL DEFAULT '{}',
    first_seen TEXT NOT NULL,
    last_seen TEXT NOT NULL
);
CREATE INDEX edge_src ON edge(src_id);
CREATE INDEX edge_dst ON edge(dst_id);

CREATE TABLE endpoint (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
    method TEXT NOT NULL,
    url TEXT NOT NULL,
    params TEXT NOT NULL DEFAULT '[]',   -- JSON array of param objects
    content_type TEXT NOT NULL DEFAULT '',
    status_code INTEGER NOT NULL DEFAULT 0,
    source TEXT NOT NULL DEFAULT '',
    confidence TEXT NOT NULL DEFAULT 'candidate',
    first_seen TEXT NOT NULL,
    last_seen TEXT NOT NULL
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
    count INTEGER NOT NULL DEFAULT 0,
    by_type TEXT NOT NULL DEFAULT '{}',
    created_at TEXT NOT NULL
);
CREATE INDEX target_set_project ON target_set(project_id, created_at DESC);

CREATE TABLE target (
    id TEXT PRIMARY KEY,
    target_set_id TEXT NOT NULL REFERENCES target_set(id) ON DELETE CASCADE,
    seq INTEGER NOT NULL,               -- 1-based (cursor semantics: seq > last)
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
    spec TEXT NOT NULL DEFAULT '{}',
    created_at TEXT NOT NULL,
    UNIQUE (project_id, name)
);

CREATE TABLE scan (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
    target_set_id TEXT NOT NULL REFERENCES target_set(id) ON DELETE CASCADE,
    pipeline TEXT NOT NULL,
    policy_snapshot TEXT NOT NULL DEFAULT '{}',
    status TEXT NOT NULL,
    progress TEXT NOT NULL DEFAULT '{}',
    stats TEXT NOT NULL DEFAULT '{}',
    error TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    started_at TEXT,
    finished_at TEXT
);
CREATE INDEX scan_project ON scan(project_id, created_at DESC);
CREATE INDEX scan_status_active ON scan(status) WHERE status IN ('pending', 'running', 'pausing', 'cancelling');

CREATE TABLE scan_stage (
    id TEXT PRIMARY KEY,
    scan_id TEXT NOT NULL REFERENCES scan(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    capability TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending',
    round INTEGER NOT NULL DEFAULT 0,
    deps TEXT NOT NULL DEFAULT '[]',       -- JSON string array
    inputs TEXT NOT NULL DEFAULT '[]',     -- JSON array of {from, convert}
    feedback TEXT,
    optional INTEGER NOT NULL DEFAULT 0,
    batch INTEGER NOT NULL DEFAULT 0,
    policy_snapshot TEXT NOT NULL DEFAULT '{}',
    total_jobs INTEGER NOT NULL DEFAULT 0,
    done_jobs INTEGER NOT NULL DEFAULT 0,
    failed_jobs INTEGER NOT NULL DEFAULT 0,
    findings INTEGER NOT NULL DEFAULT 0,
    budget_used INTEGER NOT NULL DEFAULT 0,
    error TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    started_at TEXT,
    finished_at TEXT,
    UNIQUE (scan_id, name)
);
CREATE INDEX scan_stage_scan ON scan_stage(scan_id);

-- Durable job queue. Leases are taken inside BEGIN IMMEDIATE transactions
-- (SQLite has no SKIP LOCKED; the single-writer model provides the same
-- no-double-lease guarantee). Only jobs of pending/running scans are leasable.
CREATE TABLE job (
    id TEXT PRIMARY KEY,
    scan_id TEXT NOT NULL REFERENCES scan(id) ON DELETE CASCADE,
    stage_id TEXT NOT NULL REFERENCES scan_stage(id) ON DELETE CASCADE,
    capability TEXT NOT NULL,
    input_kind TEXT NOT NULL DEFAULT '',
    inputs TEXT NOT NULL DEFAULT '[]',
    dedup_key TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'queued',
    attempt INTEGER NOT NULL DEFAULT 0,
    max_attempts INTEGER NOT NULL DEFAULT 1,
    error TEXT NOT NULL DEFAULT '',
    lease_owner TEXT NOT NULL DEFAULT '',
    lease_expires_at TEXT,
    heartbeat_at TEXT,
    created_at TEXT NOT NULL,
    started_at TEXT,
    finished_at TEXT
);
-- The scheduler always computes a dedup key (queue.Enqueue), so a plain unique
-- index is safe here (the PG-era partial WHERE dedup_key <> '' is unnecessary).
CREATE UNIQUE INDEX job_dedup ON job(stage_id, dedup_key);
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
    attrs TEXT NOT NULL DEFAULT '{}',
    observed_at TEXT NOT NULL
);
CREATE UNIQUE INDEX observation_dedup
    ON observation(scan_id, stage_id, subject_type, subject_value, state);
CREATE INDEX observation_subject ON observation(subject_type, subject_value, observed_at DESC);
CREATE INDEX observation_scan ON observation(scan_id, observed_at);

CREATE TABLE scan_event (
    seq INTEGER PRIMARY KEY AUTOINCREMENT,
    scan_id TEXT NOT NULL REFERENCES scan(id) ON DELETE CASCADE,
    type TEXT NOT NULL,
    payload TEXT NOT NULL DEFAULT '{}',
    created_at TEXT NOT NULL
);
CREATE INDEX scan_event_scan ON scan_event(scan_id, seq);

-- ---------------------------------------------------------------------------
-- Stage outputs / cursors (consolidated from the PG-era 0002)
-- ---------------------------------------------------------------------------
-- Strongly typed records produced by a stage, consumed by downstream stages.
-- seq is a global rowid counter; per-stage ordering uses (stage_id, seq).
CREATE TABLE stage_output (
    seq INTEGER PRIMARY KEY AUTOINCREMENT,
    stage_id TEXT NOT NULL REFERENCES scan_stage(id) ON DELETE CASCADE,
    scan_id TEXT NOT NULL REFERENCES scan(id) ON DELETE CASCADE,
    record TEXT NOT NULL,
    created_at TEXT NOT NULL
);
CREATE INDEX stage_output_stage ON stage_output(stage_id, seq);
CREATE INDEX stage_output_scan ON stage_output(scan_id, seq);

-- Per-(stage, source) materialization cursor (target seq or upstream
-- stage_output seq); makes batch slicing restart-safe.
CREATE TABLE stage_cursor (
    stage_id TEXT NOT NULL REFERENCES scan_stage(id) ON DELETE CASCADE,
    source TEXT NOT NULL,
    last_seq INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (stage_id, source)
);

-- ---------------------------------------------------------------------------
-- Accounts (consolidated from the PG-era 0004)
-- ---------------------------------------------------------------------------
CREATE TABLE xlens_user (
    id TEXT PRIMARY KEY,
    username TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,          -- argon2id PHC string
    role TEXT NOT NULL DEFAULT 'viewer',   -- admin | viewer (system_admin: P5)
    disabled INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL,
    last_login_at TEXT
);
CREATE INDEX xlens_user_name ON xlens_user(username);

-- +goose Down
DROP TABLE xlens_user;
DROP TABLE stage_cursor;
DROP TABLE stage_output;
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
