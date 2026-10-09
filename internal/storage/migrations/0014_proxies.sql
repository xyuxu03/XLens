-- +goose Up
-- The platform outbound-proxy pool (replaces the single yaml proxy.url): named
-- proxy endpoints managed from the console. The platform default lives in the
-- settings KV (proxy.default_id); projects select an entry via
-- egress_policy.proxy_id.
CREATE TABLE proxy (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL UNIQUE,
    url        TEXT NOT NULL,
    scheme     TEXT NOT NULL DEFAULT '',
    enabled    INTEGER NOT NULL DEFAULT 1,
    note       TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

-- +goose Down
DROP TABLE IF EXISTS proxy;
