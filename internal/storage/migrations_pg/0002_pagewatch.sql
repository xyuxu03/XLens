-- +goose Up
-- Page watch / shared content addressing / generic finding triage.
--
-- page_watch stores the durable watch definition; page_observation is an
-- append-only history (not just "previous + current"). content_blob is shared
-- by hash so page bodies and future sensitive findings can reuse one store.

CREATE TABLE page_watch (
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
    UNIQUE (project_id, url)
);
CREATE INDEX page_watch_project_updated ON page_watch(project_id, updated_at DESC, id);
CREATE INDEX page_watch_last_hash ON page_watch(last_hash) WHERE last_hash <> '';

-- content_blob stores the raw evidence bytes (page bodies, PDFs, any
-- binary the sensitive scan accepts) as BYTEA. Text consumers convert to
-- string only at an explicitly validated UTF-8 boundary — never a lossy
-- round-trip through the storage layer.
CREATE TABLE content_blob (
    hash TEXT PRIMARY KEY,
    content BYTEA NOT NULL,
    content_type TEXT NOT NULL DEFAULT '',
    size BIGINT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL
);

CREATE TABLE page_observation (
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
CREATE INDEX page_observation_watch_fetched
    ON page_observation(watch_id, fetched_at DESC, id DESC);
CREATE INDEX page_observation_body_hash ON page_observation(body_hash);
CREATE INDEX page_observation_scan
    ON page_observation(scan_id) WHERE scan_id IS NOT NULL;

-- Generic manual triage shared by secrets, vulnerabilities and takeover
-- findings. A rescan only ensures the row exists; it never overwrites the
-- human status/note. Explicit SetFindingTriage is the only path that changes
-- status/note.
CREATE TABLE finding_triage (
    project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
    asset_id TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'new',
    note TEXT NOT NULL DEFAULT '',
    updated_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (project_id, asset_id)
);
CREATE INDEX finding_triage_project_status
    ON finding_triage(project_id, status, updated_at DESC);

-- +goose Down
DROP TABLE IF EXISTS finding_triage;
DROP TABLE IF EXISTS page_observation;
DROP TABLE IF EXISTS content_blob;
DROP TABLE IF EXISTS page_watch;
