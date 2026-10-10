-- +goose Up
-- Composite index for the ListAssets ScanID EXISTS subquery: the old
-- observation_scan index only covers (scan_id, observed_at), so the
-- EXISTS check on (scan_id, subject_type, subject_value) does a full
-- scan of all observations for that scan_id on every asset row.
-- With 994k vulnerability observations this made /scans/:id/results
-- time out at 30s+. This index turns it into an index lookup.
CREATE INDEX IF NOT EXISTS observation_scan_subject
    ON observation(scan_id, subject_type, subject_value);

-- +goose Down
DROP INDEX IF EXISTS observation_scan_subject;
