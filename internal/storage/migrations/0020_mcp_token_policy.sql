-- +goose Up
ALTER TABLE xlens_mcp_token ADD COLUMN allowed_tools TEXT;
ALTER TABLE xlens_mcp_token ADD COLUMN expires_at TEXT;
ALTER TABLE xlens_mcp_token ADD COLUMN disabled INTEGER NOT NULL DEFAULT 0;

-- +goose Down
-- Additive columns are retained on downgrade to avoid destructive table rebuilds.
