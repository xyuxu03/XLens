-- +goose Up
-- XLens schema — PostgreSQL is the single production storage engine.
--
-- Type policy (native PostgreSQL types, no TEXT compatibility columns):
--   * JSON documents / string arrays: JSONB. The Go repositories read and
--     write opaque JSON bytes; pgx sends strings in text format and parses
--     them as JSONB, so no wrapper or cast helpers are needed.
--   * timestamps: TIMESTAMPTZ (absolute instants). Queries compare instants,
--     never locale-dependent text, and scans round-trip through time.Time.
--   * booleans: BOOLEAN. The Go repositories bind real bool values.
--   * counters: BIGINT; event/output ids: BIGSERIAL.
--
-- Attribute access uses JSONB operators (->>, jsonb_array_elements_text) and
-- substring matching uses strpos(); the historical SQLite-style compatibility
-- functions are gone.

CREATE SEQUENCE project_seq_num;
CREATE SEQUENCE scan_seq_num;
CREATE SEQUENCE scan_schedule_seq_num;
CREATE SEQUENCE notification_channel_seq_num;
CREATE SEQUENCE scan_batch_seq_num;
CREATE SEQUENCE icp_task_seq_num;
CREATE SEQUENCE intel_monitor_seq_num;

CREATE TABLE project (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,
    scope_domains JSONB NOT NULL DEFAULT '[]'::jsonb,
    scope_cidrs JSONB NOT NULL DEFAULT '[]'::jsonb,
    egress_policy JSONB NOT NULL DEFAULT '{}'::jsonb,
    config JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL,
    seq BIGINT NOT NULL UNIQUE
);
CREATE UNIQUE INDEX project_seq ON project(seq);

-- ---------------------------------------------------------------------------
-- Assets / edges
-- ---------------------------------------------------------------------------
CREATE TABLE asset (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
    type TEXT NOT NULL,
    value TEXT NOT NULL,
    attrs JSONB NOT NULL DEFAULT '{}'::jsonb,
    tags JSONB NOT NULL DEFAULT '[]'::jsonb,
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
    attrs JSONB NOT NULL DEFAULT '{}'::jsonb,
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
    params JSONB NOT NULL DEFAULT '[]'::jsonb,
    content_type TEXT NOT NULL DEFAULT '',
    status_code INTEGER NOT NULL DEFAULT 0,
    auth_required BOOLEAN NOT NULL DEFAULT FALSE,
    source TEXT NOT NULL DEFAULT '',
    confidence TEXT NOT NULL DEFAULT 'candidate',
    from_url TEXT NOT NULL DEFAULT '',
    first_seen TIMESTAMPTZ NOT NULL,
    last_seen TIMESTAMPTZ NOT NULL
);
CREATE UNIQUE INDEX endpoint_unique ON endpoint(project_id, method, url);
CREATE INDEX endpoint_project ON endpoint(project_id, url);
CREATE INDEX endpoint_auth ON endpoint(project_id, auth_required);

-- ---------------------------------------------------------------------------
-- Targets
-- ---------------------------------------------------------------------------
CREATE TABLE target_set (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    origin TEXT NOT NULL,
    count INTEGER NOT NULL DEFAULT 0,
    by_type JSONB NOT NULL DEFAULT '{}'::jsonb,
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
    spec JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL,
    UNIQUE (project_id, name)
);

CREATE TABLE scan (
    id TEXT PRIMARY KEY,
    seq BIGINT NOT NULL UNIQUE,
    project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
    target_set_id TEXT NOT NULL REFERENCES target_set(id) ON DELETE CASCADE,
    batch_id TEXT NOT NULL DEFAULT '',
    schedule_id TEXT NOT NULL DEFAULT '',
    pipeline TEXT NOT NULL,
    policy_snapshot JSONB NOT NULL DEFAULT '{}'::jsonb,
    status TEXT NOT NULL,
    progress JSONB NOT NULL DEFAULT '{}'::jsonb,
    error TEXT NOT NULL DEFAULT '',
    scheduler_owner TEXT NOT NULL DEFAULT '',
    scheduler_token TEXT NOT NULL DEFAULT '',
    scheduler_expires_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL,
    started_at TIMESTAMPTZ,
    finished_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX scan_seq ON scan(seq);
CREATE INDEX scan_project ON scan(project_id, created_at DESC);
CREATE INDEX scan_status_active ON scan(status) WHERE status IN ('pending', 'running', 'pausing', 'cancelling');
CREATE INDEX scan_batch_id ON scan(batch_id);
CREATE INDEX scan_schedule_id ON scan(schedule_id);
CREATE UNIQUE INDEX scan_schedule_active
    ON scan(schedule_id)
    WHERE schedule_id <> ''
      AND status IN ('pending', 'running', 'pausing', 'paused', 'cancelling');

CREATE TABLE scan_stage (
    id TEXT PRIMARY KEY,
    scan_id TEXT NOT NULL REFERENCES scan(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    capability TEXT NOT NULL,
    ordinal INTEGER NOT NULL DEFAULT 0,
    status TEXT NOT NULL DEFAULT 'pending',
    deps JSONB NOT NULL DEFAULT '[]'::jsonb,
    inputs JSONB NOT NULL DEFAULT '[]'::jsonb,
    optional BOOLEAN NOT NULL DEFAULT FALSE,
    on_failure TEXT NOT NULL DEFAULT 'abort',
    batch INTEGER NOT NULL DEFAULT 0,
    policy_snapshot JSONB NOT NULL DEFAULT '{}'::jsonb,
    total_jobs INTEGER NOT NULL DEFAULT 0,
    done_jobs INTEGER NOT NULL DEFAULT 0,
    failed_jobs INTEGER NOT NULL DEFAULT 0,
    findings INTEGER NOT NULL DEFAULT 0,
    error TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL,
    started_at TIMESTAMPTZ,
    finished_at TIMESTAMPTZ,
    UNIQUE (scan_id, name)
);
CREATE INDEX scan_stage_scan ON scan_stage(scan_id);
CREATE INDEX scan_stage_recipe_order ON scan_stage(scan_id, ordinal);

-- Durable job queue. Leasing uses SELECT ... FOR UPDATE SKIP LOCKED; expired
-- leases are requeued by RequeueExpired.
CREATE TABLE job (
    id TEXT PRIMARY KEY,
    scan_id TEXT NOT NULL REFERENCES scan(id) ON DELETE CASCADE,
    stage_id TEXT NOT NULL REFERENCES scan_stage(id) ON DELETE CASCADE,
    capability TEXT NOT NULL,
    input_kind TEXT NOT NULL DEFAULT '',
    inputs JSONB NOT NULL DEFAULT '[]'::jsonb,
    dedup_key TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'queued',
    attempt INTEGER NOT NULL DEFAULT 0,
    max_attempts INTEGER NOT NULL DEFAULT 1,
    error TEXT NOT NULL DEFAULT '',
    policy JSONB NOT NULL DEFAULT '{}'::jsonb,
    lease_owner TEXT NOT NULL DEFAULT '',
    lease_token TEXT NOT NULL DEFAULT '',
    lease_expires_at TIMESTAMPTZ,
    heartbeat_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL,
    started_at TIMESTAMPTZ,
    finished_at TIMESTAMPTZ
);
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
    attrs JSONB NOT NULL DEFAULT '{}'::jsonb,
    observed_at TIMESTAMPTZ NOT NULL
);
CREATE UNIQUE INDEX observation_dedup
    ON observation(scan_id, stage_id, subject_type, subject_value, state);
CREATE INDEX observation_subject ON observation(subject_type, subject_value, observed_at DESC);
CREATE INDEX observation_scan ON observation(scan_id, observed_at);
CREATE INDEX observation_scan_subject
    ON observation(scan_id, subject_type, subject_value);

CREATE TABLE scan_event (
    seq BIGSERIAL PRIMARY KEY,
    scan_id TEXT NOT NULL REFERENCES scan(id) ON DELETE CASCADE,
    type TEXT NOT NULL,
    payload JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX scan_event_scan ON scan_event(scan_id, seq);
CREATE INDEX scan_event_created ON scan_event(created_at);

-- ---------------------------------------------------------------------------
-- Stage outputs / cursors
-- ---------------------------------------------------------------------------
CREATE TABLE stage_output (
    seq BIGSERIAL PRIMARY KEY,
    stage_id TEXT NOT NULL REFERENCES scan_stage(id) ON DELETE CASCADE,
    scan_id TEXT NOT NULL REFERENCES scan(id) ON DELETE CASCADE,
    job_id TEXT NOT NULL DEFAULT '',
    attempt INTEGER NOT NULL DEFAULT 0,
    producer_seq BIGINT NOT NULL DEFAULT 0,
    record JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX stage_output_stage ON stage_output(stage_id, seq);
CREATE INDEX stage_output_scan ON stage_output(scan_id, seq);
CREATE UNIQUE INDEX stage_output_producer
    ON stage_output(job_id, producer_seq)
    WHERE job_id <> '';

CREATE TABLE stage_cursor (
    stage_id TEXT NOT NULL REFERENCES scan_stage(id) ON DELETE CASCADE,
    source TEXT NOT NULL,
    last_seq BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (stage_id, source)
);

-- ---------------------------------------------------------------------------
-- Accounts
-- ---------------------------------------------------------------------------
CREATE TABLE xlens_user (
    id TEXT PRIMARY KEY,
    username TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    role TEXT NOT NULL DEFAULT 'viewer',
    disabled BOOLEAN NOT NULL DEFAULT FALSE,
    session_version INTEGER NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL,
    last_login_at TIMESTAMPTZ
);
CREATE INDEX xlens_user_name ON xlens_user(username);

CREATE TABLE xlens_mcp_token (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    token_hash TEXT NOT NULL UNIQUE,
    allowed_tools JSONB,
    expires_at TIMESTAMPTZ,
    disabled BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL,
    last_used_at TIMESTAMPTZ
);
CREATE INDEX xlens_mcp_token_hash ON xlens_mcp_token(token_hash);

-- ---------------------------------------------------------------------------
-- Schedules / notifications / audit
-- ---------------------------------------------------------------------------
CREATE TABLE scan_schedule (
    id TEXT PRIMARY KEY,
    seq BIGINT NOT NULL UNIQUE,
    name TEXT NOT NULL,
    project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
    strategy TEXT NOT NULL DEFAULT '',
    pipeline TEXT NOT NULL DEFAULT '',
    preset TEXT NOT NULL DEFAULT 'normal',
    targets JSONB NOT NULL DEFAULT '[]'::jsonb,
    kind TEXT NOT NULL DEFAULT 'cron',
    run_at TIMESTAMPTZ,
    cron TEXT NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    last_run_at TIMESTAMPTZ,
    next_run_at TIMESTAMPTZ,
    last_scan_id TEXT NOT NULL DEFAULT '',
    run_count INTEGER NOT NULL DEFAULT 0,
    last_error TEXT NOT NULL DEFAULT ''
);
CREATE INDEX scan_schedule_project ON scan_schedule(project_id);
CREATE INDEX scan_schedule_due ON scan_schedule(enabled, next_run_at);
CREATE INDEX scan_schedule_kind ON scan_schedule(kind, enabled);

CREATE TABLE notification_channel (
    id TEXT PRIMARY KEY,
    seq BIGINT NOT NULL UNIQUE,
    name TEXT NOT NULL,
    kind TEXT NOT NULL,
    config JSONB NOT NULL DEFAULT '{}'::jsonb,
    events JSONB NOT NULL DEFAULT '[]'::jsonb,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    project_id TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL
);
CREATE TABLE notification_state (
    id TEXT PRIMARY KEY,
    last_event_seq BIGINT NOT NULL DEFAULT 0
);
INSERT INTO notification_state (id, last_event_seq) VALUES ('notify', 0);

CREATE TABLE xlens_audit_log (
    id TEXT PRIMARY KEY,
    created_at TIMESTAMPTZ NOT NULL,
    actor TEXT NOT NULL,
    actor_kind TEXT NOT NULL,
    action TEXT NOT NULL,
    object_type TEXT NOT NULL DEFAULT '',
    object_id TEXT NOT NULL DEFAULT '',
    detail TEXT NOT NULL DEFAULT '',
    ip TEXT NOT NULL DEFAULT ''
);
CREATE INDEX xlens_audit_created ON xlens_audit_log(created_at);
CREATE INDEX xlens_audit_action ON xlens_audit_log(action);
CREATE INDEX xlens_audit_actor ON xlens_audit_log(actor);

CREATE TABLE settings (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE proxy (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,
    url TEXT NOT NULL,
    scheme TEXT NOT NULL DEFAULT '',
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    note TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL
);

-- ---------------------------------------------------------------------------
-- Rule libraries / suppression
-- ---------------------------------------------------------------------------
CREATE TABLE fingerprint_rule (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    field TEXT NOT NULL DEFAULT 'body',
    pattern TEXT NOT NULL,
    regex BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX fingerprint_rule_name ON fingerprint_rule(name);

CREATE TABLE cdn_rule (
    id TEXT PRIMARY KEY,
    provider TEXT NOT NULL,
    cidrs JSONB NOT NULL DEFAULT '[]'::jsonb,
    cname_suffixes JSONB NOT NULL DEFAULT '[]'::jsonb,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX cdn_rule_provider ON cdn_rule(provider);
CREATE INDEX cdn_rule_enabled ON cdn_rule(enabled);

CREATE TABLE finding_suppression (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL DEFAULT '',
    template_id TEXT NOT NULL,
    target TEXT NOT NULL DEFAULT '',
    matcher TEXT NOT NULL DEFAULT '',
    reason TEXT NOT NULL DEFAULT '',
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX finding_suppression_match
    ON finding_suppression(enabled, project_id, template_id);

-- ---------------------------------------------------------------------------
-- Batches / changes
-- ---------------------------------------------------------------------------
CREATE TABLE scan_batch (
    id TEXT PRIMARY KEY,
    seq BIGINT NOT NULL,
    project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    strategy TEXT NOT NULL,
    preset TEXT NOT NULL,
    params_json JSONB,
    override_json JSONB,
    status TEXT NOT NULL,
    target_count INTEGER NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL,
    finished_at TIMESTAMPTZ
);
CREATE INDEX scan_batch_project_seq ON scan_batch(project_id, seq);

CREATE TABLE asset_change (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL,
    schedule_id TEXT NOT NULL,
    scan_id TEXT NOT NULL,
    asset_type TEXT NOT NULL,
    asset_key TEXT NOT NULL,
    change_type TEXT NOT NULL,
    diff_json JSONB,
    created_at TIMESTAMPTZ NOT NULL,
    UNIQUE (schedule_id, scan_id, asset_type, asset_key, change_type)
);
CREATE INDEX asset_change_schedule ON asset_change(schedule_id, created_at);
CREATE INDEX asset_change_scan ON asset_change(scan_id);

-- ---------------------------------------------------------------------------
-- ICP / intel / notification delivery
-- ---------------------------------------------------------------------------
CREATE TABLE icp_task (
    id TEXT PRIMARY KEY,
    seq BIGINT NOT NULL,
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
    records_json JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_at TIMESTAMPTZ NOT NULL,
    started_at TIMESTAMPTZ,
    finished_at TIMESTAMPTZ
);
CREATE INDEX icp_task_seq ON icp_task(seq);
CREATE INDEX icp_task_status ON icp_task(status);

CREATE TABLE intel_monitor (
    id TEXT PRIMARY KEY,
    seq BIGINT NOT NULL,
    name TEXT NOT NULL,
    kind TEXT NOT NULL,
    query TEXT NOT NULL,
    cron TEXT NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    run_count INTEGER NOT NULL DEFAULT 0,
    last_run_at TIMESTAMPTZ,
    next_run_at TIMESTAMPTZ,
    last_error TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL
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
    first_seen TIMESTAMPTZ NOT NULL,
    last_seen TIMESTAMPTZ NOT NULL,
    UNIQUE (monitor_id, fingerprint)
);
CREATE INDEX intel_result_monitor ON intel_result(monitor_id, last_seen);

CREATE TABLE intel_run (
    id TEXT PRIMARY KEY,
    monitor_id TEXT NOT NULL REFERENCES intel_monitor(id) ON DELETE CASCADE,
    status TEXT NOT NULL,
    total INTEGER NOT NULL DEFAULT 0,
    new_count INTEGER NOT NULL DEFAULT 0,
    error TEXT NOT NULL DEFAULT '',
    started_at TIMESTAMPTZ NOT NULL,
    finished_at TIMESTAMPTZ
);
CREATE INDEX intel_run_monitor ON intel_run(monitor_id, started_at);

CREATE TABLE notification_delivery (
    event_seq BIGINT NOT NULL,
    channel_id TEXT NOT NULL REFERENCES notification_channel(id) ON DELETE CASCADE,
    event_type TEXT NOT NULL,
    delivered_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (event_seq, channel_id, event_type)
);
CREATE INDEX notification_delivery_channel ON notification_delivery(channel_id, event_seq);

-- +goose Down
DROP TABLE IF EXISTS notification_delivery;
DROP TABLE IF EXISTS intel_run;
DROP TABLE IF EXISTS intel_result;
DROP TABLE IF EXISTS intel_monitor;
DROP TABLE IF EXISTS icp_task;
DROP TABLE IF EXISTS asset_change;
DROP TABLE IF EXISTS scan_batch;
DROP TABLE IF EXISTS finding_suppression;
DROP TABLE IF EXISTS cdn_rule;
DROP TABLE IF EXISTS fingerprint_rule;
DROP TABLE IF EXISTS proxy;
DROP TABLE IF EXISTS settings;
DROP TABLE IF EXISTS xlens_audit_log;
DROP TABLE IF EXISTS notification_state;
DROP TABLE IF EXISTS notification_channel;
DROP TABLE IF EXISTS scan_schedule;
DROP TABLE IF EXISTS xlens_mcp_token;
DROP TABLE IF EXISTS xlens_user;
DROP TABLE IF EXISTS stage_cursor;
DROP TABLE IF EXISTS stage_output;
DROP TABLE IF EXISTS scan_event;
DROP TABLE IF EXISTS observation;
DROP TABLE IF EXISTS job;
DROP TABLE IF EXISTS scan_stage;
DROP TABLE IF EXISTS scan;
DROP TABLE IF EXISTS scan_policy;
DROP TABLE IF EXISTS target;
DROP TABLE IF EXISTS target_set;
DROP TABLE IF EXISTS endpoint;
DROP TABLE IF EXISTS edge;
DROP TABLE IF EXISTS asset;
DROP TABLE IF EXISTS project;
DROP SEQUENCE IF EXISTS intel_monitor_seq_num;
DROP SEQUENCE IF EXISTS icp_task_seq_num;
DROP SEQUENCE IF EXISTS scan_batch_seq_num;
DROP SEQUENCE IF EXISTS notification_channel_seq_num;
DROP SEQUENCE IF EXISTS scan_schedule_seq_num;
DROP SEQUENCE IF EXISTS scan_seq_num;
DROP SEQUENCE IF EXISTS project_seq_num;
