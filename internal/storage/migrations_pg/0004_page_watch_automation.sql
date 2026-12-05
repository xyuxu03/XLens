-- +goose Up
-- Page-watch automation state.
--
-- The watch itself stays a definition; an enabled watch with a due
-- next_run_at and no active_scan_id is claimed by one runner tick, which
-- creates a normal fixed page_watch scan through scan.ScanService (the only
-- execution path). active_scan_id stores either a temporary claim token
-- ("claim_<uuid>") or the created scan id and prevents duplicate 30-second
-- firings; consecutive_failures backs failures off instead of tight-looping.

ALTER TABLE page_watch ADD COLUMN next_run_at TIMESTAMPTZ;
ALTER TABLE page_watch ADD COLUMN active_scan_id TEXT NOT NULL DEFAULT '';
ALTER TABLE page_watch ADD COLUMN last_error TEXT NOT NULL DEFAULT '';
ALTER TABLE page_watch ADD COLUMN last_attempt_at TIMESTAMPTZ;
ALTER TABLE page_watch ADD COLUMN consecutive_failures INTEGER NOT NULL DEFAULT 0;

-- Newly enabled watches start immediately.
UPDATE page_watch
SET next_run_at = created_at
WHERE enabled AND next_run_at IS NULL;

CREATE INDEX page_watch_due
    ON page_watch(next_run_at, id)
    WHERE enabled AND active_scan_id = '' AND next_run_at IS NOT NULL;
CREATE INDEX page_watch_active ON page_watch(active_scan_id)
    WHERE active_scan_id <> '';

-- +goose Down
DROP INDEX IF EXISTS page_watch_active;
DROP INDEX IF EXISTS page_watch_due;
ALTER TABLE page_watch DROP COLUMN IF EXISTS consecutive_failures;
ALTER TABLE page_watch DROP COLUMN IF EXISTS last_attempt_at;
ALTER TABLE page_watch DROP COLUMN IF EXISTS last_error;
ALTER TABLE page_watch DROP COLUMN IF EXISTS active_scan_id;
ALTER TABLE page_watch DROP COLUMN IF EXISTS next_run_at;
