-- +goose Up
-- Human-friendly display sequence for scans (ADR 0009 product polish):
-- the UI shows #1, #2, #3… instead of the scan_<uuid> id; the full id stays
-- the stable key in the database and APIs.
ALTER TABLE scan ADD COLUMN seq INTEGER NOT NULL DEFAULT 0;
-- Backfill existing rows (rowid order) before enforcing uniqueness.
UPDATE scan SET seq = (SELECT COUNT(*) FROM scan s2 WHERE s2.rowid <= scan.rowid);
CREATE UNIQUE INDEX scan_seq ON scan(seq);

-- +goose Down
DROP INDEX scan_seq;
-- column stays (SQLite ALTER DROP COLUMN requires 3.35+); harmless.
