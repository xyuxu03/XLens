-- +goose Up
-- Incremented whenever credentials, role or enabled state change. Both access
-- and refresh JWTs carry this version and are checked against the current row.
ALTER TABLE xlens_user ADD COLUMN session_version INTEGER NOT NULL DEFAULT 0;

-- +goose Down
-- SQLite cannot drop a column while preserving older goose baselines on every
-- supported release. Rebuild the account table without changing its keys.
CREATE TABLE xlens_user_without_session_version (
    id TEXT PRIMARY KEY,
    username TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    role TEXT NOT NULL DEFAULT 'viewer',
    disabled INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL,
    last_login_at TEXT
);
INSERT INTO xlens_user_without_session_version
    (id, username, password_hash, role, disabled, created_at, last_login_at)
SELECT id, username, password_hash, role, disabled, created_at, last_login_at
FROM xlens_user;
DROP TABLE xlens_user;
ALTER TABLE xlens_user_without_session_version RENAME TO xlens_user;
CREATE INDEX xlens_user_name ON xlens_user(username);
