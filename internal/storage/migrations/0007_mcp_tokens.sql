-- +goose Up
-- MCP agent credentials (architecture §11): non-interactive Bearer tokens
-- issued from the console. Only the SHA-256 hash is stored; the plaintext is
-- shown exactly once at issuance.
CREATE TABLE xlens_mcp_token (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    token_hash TEXT NOT NULL UNIQUE,
    created_at TEXT NOT NULL,
    last_used_at TEXT
);
CREATE INDEX xlens_mcp_token_hash ON xlens_mcp_token(token_hash);

-- +goose Down
DROP TABLE xlens_mcp_token;