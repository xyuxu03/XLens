-- +goose Up
-- User-defined pipeline templates (ADR 0010). The spec is the canonical
-- declarative document; schema_version gates cross-version compatibility.
CREATE TABLE pipeline (
    id TEXT PRIMARY KEY,
    seq INTEGER NOT NULL UNIQUE,
    name TEXT NOT NULL UNIQUE,
    title TEXT NOT NULL DEFAULT '',
    description TEXT NOT NULL DEFAULT '',
    scope TEXT NOT NULL DEFAULT 'global',      -- global|project
    project_id TEXT REFERENCES project(id) ON DELETE CASCADE,
    spec TEXT NOT NULL,
    schema_version INTEGER NOT NULL DEFAULT 1,
    version INTEGER NOT NULL DEFAULT 1,
    created_by TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE INDEX pipeline_project ON pipeline(project_id);

-- The resolved spec snapshot a custom-pipeline scan ran with (replay/clone).
ALTER TABLE scan ADD COLUMN spec_snapshot TEXT NOT NULL DEFAULT '';
-- Per-stage failure policy (abort|continue, ADR 0010).
ALTER TABLE scan_stage ADD COLUMN on_failure TEXT NOT NULL DEFAULT 'abort';

-- +goose Down
ALTER TABLE scan_stage DROP COLUMN on_failure;
ALTER TABLE scan DROP COLUMN spec_snapshot;
DROP TABLE pipeline;
