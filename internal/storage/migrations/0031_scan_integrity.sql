-- +goose Up
-- Lease fencing and producer idempotency for crash-safe scanner recovery.
-- Empty lease_token / job_id values are retained for rows written by older
-- versions; every newly leased job receives a fresh random token.
ALTER TABLE job ADD COLUMN lease_token TEXT NOT NULL DEFAULT '';

ALTER TABLE stage_output ADD COLUMN job_id TEXT NOT NULL DEFAULT '';
ALTER TABLE stage_output ADD COLUMN attempt INTEGER NOT NULL DEFAULT 0;
ALTER TABLE stage_output ADD COLUMN producer_seq INTEGER NOT NULL DEFAULT 0;
CREATE UNIQUE INDEX stage_output_producer
    ON stage_output(job_id, producer_seq)
    WHERE job_id <> '';

-- A short-lived CAS lease serializes schedulers from different processes.
-- NULL values keep pre-migration scans immediately recoverable.
ALTER TABLE scan ADD COLUMN scheduler_owner TEXT NOT NULL DEFAULT '';
ALTER TABLE scan ADD COLUMN scheduler_token TEXT NOT NULL DEFAULT '';
ALTER TABLE scan ADD COLUMN scheduler_expires_at TEXT;

-- +goose Down
ALTER TABLE scan DROP COLUMN scheduler_expires_at;
ALTER TABLE scan DROP COLUMN scheduler_token;
ALTER TABLE scan DROP COLUMN scheduler_owner;
DROP INDEX stage_output_producer;
ALTER TABLE stage_output DROP COLUMN producer_seq;
ALTER TABLE stage_output DROP COLUMN attempt;
ALTER TABLE stage_output DROP COLUMN job_id;
ALTER TABLE job DROP COLUMN lease_token;
