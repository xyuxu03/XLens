-- XLens PostgreSQL schema — single idempotent initialization.
--
-- PostgreSQL is the single production storage engine. The application runs
-- this file on every boot; every statement is safe to re-run on an existing
-- database (CREATE ... IF NOT EXISTS / ON CONFLICT DO NOTHING). There are no
-- versioned migration files.
--
-- Type policy (native PostgreSQL types, no TEXT compatibility columns):
--   * JSON documents / string arrays: JSONB.
--   * timestamps: TIMESTAMPTZ (absolute instants).
--   * booleans: BOOLEAN.
--   * counters: BIGINT; event/output ids: BIGSERIAL.

CREATE SEQUENCE IF NOT EXISTS project_seq_num;
CREATE SEQUENCE IF NOT EXISTS scan_seq_num;
CREATE SEQUENCE IF NOT EXISTS scan_schedule_seq_num;
CREATE SEQUENCE IF NOT EXISTS notification_channel_seq_num;
CREATE SEQUENCE IF NOT EXISTS scan_batch_seq_num;
CREATE SEQUENCE IF NOT EXISTS icp_task_seq_num;
CREATE SEQUENCE IF NOT EXISTS intel_monitor_seq_num;

CREATE TABLE IF NOT EXISTS project (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,
    scope_domains JSONB NOT NULL DEFAULT '[]'::jsonb,
    scope_cidrs JSONB NOT NULL DEFAULT '[]'::jsonb,
    egress_policy JSONB NOT NULL DEFAULT '{}'::jsonb,
    config JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL,
    seq BIGINT NOT NULL UNIQUE
);
CREATE UNIQUE INDEX IF NOT EXISTS project_seq ON project(seq);

-- ---------------------------------------------------------------------------
-- Assets / edges
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS asset (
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
CREATE UNIQUE INDEX IF NOT EXISTS asset_unique ON asset(project_id, type, value);
CREATE INDEX IF NOT EXISTS asset_project_type ON asset(project_id, type);
CREATE INDEX IF NOT EXISTS asset_source_scan ON asset(source_scan_id) WHERE source_scan_id <> '';

CREATE TABLE IF NOT EXISTS edge (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
    src_id TEXT NOT NULL,
    dst_id TEXT NOT NULL,
    relation TEXT NOT NULL,
    attrs JSONB NOT NULL DEFAULT '{}'::jsonb,
    first_seen TIMESTAMPTZ NOT NULL,
    last_seen TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS edge_src ON edge(src_id);
CREATE INDEX IF NOT EXISTS edge_dst ON edge(dst_id);

CREATE TABLE IF NOT EXISTS endpoint (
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
CREATE UNIQUE INDEX IF NOT EXISTS endpoint_unique ON endpoint(project_id, method, url);
CREATE INDEX IF NOT EXISTS endpoint_project ON endpoint(project_id, url);
CREATE INDEX IF NOT EXISTS endpoint_auth ON endpoint(project_id, auth_required);

-- ---------------------------------------------------------------------------
-- Targets
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS target_set (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    origin TEXT NOT NULL,
    count INTEGER NOT NULL DEFAULT 0,
    by_type JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS target_set_project ON target_set(project_id, created_at DESC);

CREATE TABLE IF NOT EXISTS target (
    id TEXT PRIMARY KEY,
    target_set_id TEXT NOT NULL REFERENCES target_set(id) ON DELETE CASCADE,
    seq BIGINT NOT NULL,
    type TEXT NOT NULL,
    value TEXT NOT NULL,
    state TEXT NOT NULL DEFAULT 'pending',
    expanded_from TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS target_set_seq ON target(target_set_id, seq);

-- ---------------------------------------------------------------------------
-- Scans
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS scan_policy (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    preset TEXT NOT NULL DEFAULT 'normal',
    spec JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL,
    UNIQUE (project_id, name)
);

CREATE TABLE IF NOT EXISTS scan (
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
CREATE UNIQUE INDEX IF NOT EXISTS scan_seq ON scan(seq);
CREATE INDEX IF NOT EXISTS scan_project ON scan(project_id, created_at DESC);
CREATE INDEX IF NOT EXISTS scan_status_active ON scan(status) WHERE status IN ('pending', 'running', 'pausing', 'cancelling');
CREATE INDEX IF NOT EXISTS scan_batch_id ON scan(batch_id);
CREATE INDEX IF NOT EXISTS scan_schedule_id ON scan(schedule_id);
CREATE UNIQUE INDEX IF NOT EXISTS scan_schedule_active
    ON scan(schedule_id)
    WHERE schedule_id <> ''
      AND status IN ('pending', 'running', 'pausing', 'paused', 'cancelling');

CREATE TABLE IF NOT EXISTS scan_stage (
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
CREATE INDEX IF NOT EXISTS scan_stage_scan ON scan_stage(scan_id);
CREATE INDEX IF NOT EXISTS scan_stage_recipe_order ON scan_stage(scan_id, ordinal);

-- Durable job queue. Leasing uses SELECT ... FOR UPDATE SKIP LOCKED; expired
-- leases are requeued by RequeueExpired.
CREATE TABLE IF NOT EXISTS job (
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
CREATE UNIQUE INDEX IF NOT EXISTS job_dedup ON job(stage_id, dedup_key);
CREATE INDEX IF NOT EXISTS job_queue ON job(capability, created_at) WHERE status = 'queued';
CREATE INDEX IF NOT EXISTS job_lease ON job(lease_expires_at) WHERE status IN ('leased', 'running');
CREATE INDEX IF NOT EXISTS job_stage ON job(stage_id);
CREATE INDEX IF NOT EXISTS job_scan ON job(scan_id);

-- ---------------------------------------------------------------------------
-- Observations / events
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS observation (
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
CREATE UNIQUE INDEX IF NOT EXISTS observation_dedup
    ON observation(scan_id, stage_id, subject_type, subject_value, state);
CREATE INDEX IF NOT EXISTS observation_subject ON observation(subject_type, subject_value, observed_at DESC);
CREATE INDEX IF NOT EXISTS observation_scan ON observation(scan_id, observed_at);
CREATE INDEX IF NOT EXISTS observation_scan_subject
    ON observation(scan_id, subject_type, subject_value);

CREATE TABLE IF NOT EXISTS scan_event (
    seq BIGSERIAL PRIMARY KEY,
    scan_id TEXT NOT NULL REFERENCES scan(id) ON DELETE CASCADE,
    type TEXT NOT NULL,
    payload JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS scan_event_scan ON scan_event(scan_id, seq);
CREATE INDEX IF NOT EXISTS scan_event_created ON scan_event(created_at);

-- ---------------------------------------------------------------------------
-- Stage outputs / cursors
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS stage_output (
    seq BIGSERIAL PRIMARY KEY,
    stage_id TEXT NOT NULL REFERENCES scan_stage(id) ON DELETE CASCADE,
    scan_id TEXT NOT NULL REFERENCES scan(id) ON DELETE CASCADE,
    job_id TEXT NOT NULL DEFAULT '',
    attempt INTEGER NOT NULL DEFAULT 0,
    producer_seq BIGINT NOT NULL DEFAULT 0,
    record JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS stage_output_stage ON stage_output(stage_id, seq);
CREATE INDEX IF NOT EXISTS stage_output_scan ON stage_output(scan_id, seq);
CREATE UNIQUE INDEX IF NOT EXISTS stage_output_producer
    ON stage_output(job_id, producer_seq)
    WHERE job_id <> '';

CREATE TABLE IF NOT EXISTS stage_cursor (
    stage_id TEXT NOT NULL REFERENCES scan_stage(id) ON DELETE CASCADE,
    source TEXT NOT NULL,
    last_seq BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (stage_id, source)
);

-- ---------------------------------------------------------------------------
-- Accounts
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS xlens_user (
    id TEXT PRIMARY KEY,
    username TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    role TEXT NOT NULL DEFAULT 'viewer',
    disabled BOOLEAN NOT NULL DEFAULT FALSE,
    session_version INTEGER NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL,
    last_login_at TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS xlens_user_name ON xlens_user(username);

CREATE TABLE IF NOT EXISTS xlens_mcp_token (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    token_hash TEXT NOT NULL UNIQUE,
    allowed_tools JSONB,
    expires_at TIMESTAMPTZ,
    disabled BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL,
    last_used_at TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS xlens_mcp_token_hash ON xlens_mcp_token(token_hash);

-- ---------------------------------------------------------------------------
-- Schedules / notifications / audit
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS scan_schedule (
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
CREATE INDEX IF NOT EXISTS scan_schedule_project ON scan_schedule(project_id);
CREATE INDEX IF NOT EXISTS scan_schedule_due ON scan_schedule(enabled, next_run_at);
CREATE INDEX IF NOT EXISTS scan_schedule_kind ON scan_schedule(kind, enabled);

CREATE TABLE IF NOT EXISTS notification_channel (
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
CREATE TABLE IF NOT EXISTS notification_state (
    id TEXT PRIMARY KEY,
    last_event_seq BIGINT NOT NULL DEFAULT 0
);
INSERT INTO notification_state (id, last_event_seq) VALUES ('notify', 0)
ON CONFLICT (id) DO NOTHING;

CREATE TABLE IF NOT EXISTS xlens_audit_log (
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
CREATE INDEX IF NOT EXISTS xlens_audit_created ON xlens_audit_log(created_at);
CREATE INDEX IF NOT EXISTS xlens_audit_action ON xlens_audit_log(action);
CREATE INDEX IF NOT EXISTS xlens_audit_actor ON xlens_audit_log(actor);

CREATE TABLE IF NOT EXISTS settings (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS proxy (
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
CREATE TABLE IF NOT EXISTS fingerprint_rule (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    field TEXT NOT NULL DEFAULT 'body',
    pattern TEXT NOT NULL,
    regex BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS fingerprint_rule_name ON fingerprint_rule(name);

CREATE TABLE IF NOT EXISTS cdn_rule (
    id TEXT PRIMARY KEY,
    provider TEXT NOT NULL,
    cidrs JSONB NOT NULL DEFAULT '[]'::jsonb,
    cname_suffixes JSONB NOT NULL DEFAULT '[]'::jsonb,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS cdn_rule_provider ON cdn_rule(provider);
CREATE INDEX IF NOT EXISTS cdn_rule_enabled ON cdn_rule(enabled);

CREATE TABLE IF NOT EXISTS finding_suppression (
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
CREATE INDEX IF NOT EXISTS finding_suppression_match
    ON finding_suppression(enabled, project_id, template_id);

-- ---------------------------------------------------------------------------
-- Batches / changes
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS scan_batch (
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
CREATE INDEX IF NOT EXISTS scan_batch_project_seq ON scan_batch(project_id, seq);

CREATE TABLE IF NOT EXISTS asset_change (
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
CREATE INDEX IF NOT EXISTS asset_change_schedule ON asset_change(schedule_id, created_at);
CREATE INDEX IF NOT EXISTS asset_change_scan ON asset_change(scan_id);

-- ---------------------------------------------------------------------------
-- ICP / intel / notification delivery
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS icp_task (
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
CREATE INDEX IF NOT EXISTS icp_task_seq ON icp_task(seq);
CREATE INDEX IF NOT EXISTS icp_task_status ON icp_task(status);

CREATE TABLE IF NOT EXISTS intel_monitor (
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
CREATE INDEX IF NOT EXISTS intel_monitor_seq ON intel_monitor(seq);
CREATE INDEX IF NOT EXISTS intel_monitor_next ON intel_monitor(enabled, next_run_at);

CREATE TABLE IF NOT EXISTS intel_result (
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
CREATE INDEX IF NOT EXISTS intel_result_monitor ON intel_result(monitor_id, last_seen);

CREATE TABLE IF NOT EXISTS intel_run (
    id TEXT PRIMARY KEY,
    monitor_id TEXT NOT NULL REFERENCES intel_monitor(id) ON DELETE CASCADE,
    status TEXT NOT NULL,
    total INTEGER NOT NULL DEFAULT 0,
    new_count INTEGER NOT NULL DEFAULT 0,
    error TEXT NOT NULL DEFAULT '',
    started_at TIMESTAMPTZ NOT NULL,
    finished_at TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS intel_run_monitor ON intel_run(monitor_id, started_at);

CREATE TABLE IF NOT EXISTS notification_delivery (
    event_seq BIGINT NOT NULL,
    channel_id TEXT NOT NULL REFERENCES notification_channel(id) ON DELETE CASCADE,
    event_type TEXT NOT NULL,
    delivered_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (event_seq, channel_id, event_type)
);
CREATE INDEX IF NOT EXISTS notification_delivery_channel ON notification_delivery(channel_id, event_seq);

-- ---------------------------------------------------------------------------
-- Page watch / shared content addressing / generic finding triage
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS page_watch (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
    url TEXT NOT NULL,
    kind TEXT NOT NULL DEFAULT 'page',
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    interval_seconds BIGINT NOT NULL DEFAULT 0,
    cron TEXT NOT NULL DEFAULT '',
    last_status INTEGER NOT NULL DEFAULT 0,
    last_hash TEXT NOT NULL DEFAULT '',
    last_fetched_at TIMESTAMPTZ,
    last_changed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    next_run_at TIMESTAMPTZ,
    active_scan_id TEXT NOT NULL DEFAULT '',
    last_error TEXT NOT NULL DEFAULT '',
    last_attempt_at TIMESTAMPTZ,
    consecutive_failures INTEGER NOT NULL DEFAULT 0,
    UNIQUE (project_id, url)
);
CREATE INDEX IF NOT EXISTS page_watch_project_updated ON page_watch(project_id, updated_at DESC, id);
CREATE INDEX IF NOT EXISTS page_watch_last_hash ON page_watch(last_hash) WHERE last_hash <> '';
CREATE INDEX IF NOT EXISTS page_watch_due
    ON page_watch(next_run_at, id)
    WHERE enabled AND active_scan_id = '' AND next_run_at IS NOT NULL;
CREATE INDEX IF NOT EXISTS page_watch_active ON page_watch(active_scan_id)
    WHERE active_scan_id <> '';

-- Raw evidence bytes (page bodies, PDFs, any binary the sensitive scan
-- accepts) stored once by hash as BYTEA.
CREATE TABLE IF NOT EXISTS content_blob (
    hash TEXT PRIMARY KEY,
    content BYTEA NOT NULL,
    content_type TEXT NOT NULL DEFAULT '',
    size BIGINT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL
);

CREATE TABLE IF NOT EXISTS page_observation (
    id BIGSERIAL PRIMARY KEY,
    watch_id TEXT NOT NULL REFERENCES page_watch(id) ON DELETE CASCADE,
    scan_id TEXT REFERENCES scan(id) ON DELETE SET NULL,
    status_code INTEGER NOT NULL DEFAULT 0,
    body_hash TEXT NOT NULL,
    length BIGINT NOT NULL DEFAULT 0,
    similarity DOUBLE PRECISION NOT NULL DEFAULT 0,
    change_kind TEXT NOT NULL DEFAULT 'unchanged',
    fetched_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS page_observation_watch_fetched
    ON page_observation(watch_id, fetched_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS page_observation_body_hash ON page_observation(body_hash);
CREATE INDEX IF NOT EXISTS page_observation_scan
    ON page_observation(scan_id) WHERE scan_id IS NOT NULL;

-- Generic manual triage shared by secrets, vulnerabilities and takeover
-- findings. A rescan only ensures the row exists; it never overwrites the
-- human status/note.
CREATE TABLE IF NOT EXISTS finding_triage (
    project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
    asset_id TEXT NOT NULL REFERENCES asset(id) ON DELETE CASCADE,
    status TEXT NOT NULL DEFAULT 'new',
    note TEXT NOT NULL DEFAULT '',
    updated_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (project_id, asset_id)
);
CREATE INDEX IF NOT EXISTS finding_triage_project_status
    ON finding_triage(project_id, status, updated_at DESC);
CREATE INDEX IF NOT EXISTS finding_triage_asset ON finding_triage(asset_id);

-- ---------------------------------------------------------------------------
-- User-managed sensitive rules
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS sensitive_rule (
    id TEXT PRIMARY KEY,
    project_id TEXT REFERENCES project(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    pattern TEXT NOT NULL,
    keywords JSONB NOT NULL DEFAULT '[]'::jsonb,
    severity TEXT NOT NULL DEFAULT 'medium',
    value_group INTEGER NOT NULL DEFAULT 0,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    description TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS sensitive_rule_global_name
    ON sensitive_rule(name) WHERE project_id IS NULL;
CREATE UNIQUE INDEX IF NOT EXISTS sensitive_rule_project_name
    ON sensitive_rule(project_id, name) WHERE project_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS sensitive_rule_project_updated
    ON sensitive_rule(project_id, updated_at DESC, id);

-- Project-scoped enable/disable overrides for builtin and global custom rules.
CREATE TABLE IF NOT EXISTS sensitive_rule_override (
    project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
    rule_id TEXT NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (project_id, rule_id)
);
CREATE INDEX IF NOT EXISTS sensitive_rule_override_rule ON sensitive_rule_override(rule_id);

-- ---------------------------------------------------------------------------
-- Fixed dictionary store
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS dictionary_entry (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name TEXT NOT NULL,
    kind TEXT NOT NULL DEFAULT 'entry',      -- entry | username | password
    value TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (name, kind, value)
);
CREATE INDEX IF NOT EXISTS dictionary_entry_name ON dictionary_entry(name);

CREATE TABLE IF NOT EXISTS dictionary_state (
    name TEXT PRIMARY KEY,
    modified BOOLEAN NOT NULL DEFAULT FALSE,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
