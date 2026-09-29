-- +goose Up
-- Endpoint auth signal (recon intelligence layer): observed 401/403 means the
-- endpoint demands credentials. Agents query auth_required=true to find the
-- endpoints worth auth-bypass testing, and auth_required=false to focus on the
-- exposed surface without re-probing.
ALTER TABLE endpoint ADD COLUMN auth_required INTEGER NOT NULL DEFAULT 0;

-- Supports the search_endpoints filter (project + auth_required is the
-- highest-signal query for triage: "give me every endpoint on this host that
-- wants auth").
CREATE INDEX endpoint_auth ON endpoint(project_id, auth_required);

-- +goose Down
-- column stays (SQLite ALTER DROP COLUMN requires 3.35+); harmless.
DROP INDEX IF EXISTS endpoint_auth;
