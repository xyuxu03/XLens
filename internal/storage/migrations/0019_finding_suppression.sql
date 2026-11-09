-- +goose Up
-- False-positive rules suppress vulnerability assets in every normal asset
-- query without deleting the original observations or request/response proof.
CREATE TABLE IF NOT EXISTS finding_suppression (
    id          TEXT PRIMARY KEY,
    project_id  TEXT NOT NULL DEFAULT '',
    template_id TEXT NOT NULL,
    target      TEXT NOT NULL DEFAULT '',
    matcher     TEXT NOT NULL DEFAULT '',
    reason      TEXT NOT NULL DEFAULT '',
    enabled     INTEGER NOT NULL DEFAULT 1,
    created_by  TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS finding_suppression_match
    ON finding_suppression(enabled, project_id, template_id);

-- +goose Down
DROP TABLE IF EXISTS finding_suppression;
