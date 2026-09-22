-- +goose Up
-- Endpoint provenance: the asset URL each endpoint was mined from (the JS
-- file, the HTML page, the OpenAPI spec document).
ALTER TABLE endpoint ADD COLUMN from_url TEXT NOT NULL DEFAULT '';

-- +goose Down
-- column stays (SQLite ALTER DROP COLUMN requires 3.35+); harmless.
