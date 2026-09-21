-- +goose Up
-- XLens accounts (console login; agents keep using the static config token).

CREATE TABLE xlens_user (
    id TEXT PRIMARY KEY,
    username TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,          -- argon2id PHC string
    role TEXT NOT NULL DEFAULT 'viewer',  -- admin | viewer
    disabled BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL,
    last_login_at TIMESTAMPTZ
);
CREATE INDEX xlens_user_name ON xlens_user(username);

-- +goose Down
DROP TABLE xlens_user;
