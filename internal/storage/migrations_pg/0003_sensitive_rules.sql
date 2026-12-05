-- +goose Up
-- User-managed sensitive rules. Built-in rules remain in the adapter catalog;
-- this table stores only custom rules plus project-level disable overrides.

CREATE TABLE sensitive_rule (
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

-- Global and project-local names are each unique. Two partial indexes keep
-- this portable to PostgreSQL versions without UNIQUE NULLS NOT DISTINCT.
CREATE UNIQUE INDEX sensitive_rule_global_name
    ON sensitive_rule(name) WHERE project_id IS NULL;
CREATE UNIQUE INDEX sensitive_rule_project_name
    ON sensitive_rule(project_id, name) WHERE project_id IS NOT NULL;
CREATE INDEX sensitive_rule_project_updated
    ON sensitive_rule(project_id, updated_at DESC, id);

-- Project-scoped enable/disable overrides for builtin and global custom rules.
-- rule_id is "builtin:<catalog-id>" or the custom rule UUID.
CREATE TABLE sensitive_rule_override (
    project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
    rule_id TEXT NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (project_id, rule_id)
);
CREATE INDEX sensitive_rule_override_rule ON sensitive_rule_override(rule_id);

-- Data-integrity repair: 0002 introduced finding_triage with only a project
-- FK. All current callers key it by asset.id, so remove historical orphans
-- first, then enforce the cascading asset FK.
DELETE FROM finding_triage ft
WHERE NOT EXISTS (SELECT 1 FROM asset a WHERE a.id = ft.asset_id);
CREATE INDEX finding_triage_asset ON finding_triage(asset_id);
ALTER TABLE finding_triage
    ADD CONSTRAINT finding_triage_asset_id_fkey
    FOREIGN KEY (asset_id) REFERENCES asset(id) ON DELETE CASCADE;

-- +goose Down
ALTER TABLE finding_triage DROP CONSTRAINT IF EXISTS finding_triage_asset_id_fkey;
DROP INDEX IF EXISTS finding_triage_asset;
DROP TABLE IF EXISTS sensitive_rule_override;
DROP TABLE IF EXISTS sensitive_rule;
