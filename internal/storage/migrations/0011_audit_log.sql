-- +goose Up
-- Audit log (批次 5): security-relevant operations (login, user/token
-- management, scope/egress/auth changes, deletions, notification channel
-- CRUD). Retention rides events.retention_days (same janitor cadence).
CREATE TABLE xlens_audit_log (
    id TEXT PRIMARY KEY,
    created_at TEXT NOT NULL,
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

-- +goose Down
DROP TABLE xlens_audit_log;
