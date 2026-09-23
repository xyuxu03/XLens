-- +goose Up
-- Human-friendly display sequence for projects (same pattern as 0004 for
-- scans): the UI and public addressing use plain integers; the full
-- proj_<uuid> id remains the stable key in the database and APIs.
ALTER TABLE project ADD COLUMN seq INTEGER NOT NULL DEFAULT 0;
-- Backfill existing rows (rowid order) before enforcing uniqueness.
UPDATE project SET seq = (SELECT COUNT(*) FROM project p2 WHERE p2.rowid <= project.rowid);
CREATE UNIQUE INDEX project_seq ON project(seq);

-- +goose Down
DROP INDEX project_seq;
-- column stays (SQLite ALTER DROP COLUMN requires 3.35+); harmless.
