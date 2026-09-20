-- +goose Up
-- Scanner Core M3: self-describing stage inputs, stage output records, and
-- restart-safe materialization cursors. See docs/architecture.md §5.4/§6.

ALTER TABLE scan_stage ADD COLUMN inputs JSONB NOT NULL DEFAULT '[]';

-- Strongly typed records produced by a stage, consumed by downstream stages.
-- seq is globally monotonic; per-stage ordering uses (stage_id, seq).
CREATE TABLE stage_output (
    seq BIGSERIAL,
    stage_id TEXT NOT NULL REFERENCES scan_stage(id) ON DELETE CASCADE,
    scan_id TEXT NOT NULL REFERENCES scan(id) ON DELETE CASCADE,
    record JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (stage_id, seq)
);
CREATE INDEX stage_output_scan ON stage_output(scan_id, seq);

-- Per-(stage, source) materialization cursor (target_set seq or upstream
-- stage_output seq). Makes batch slicing restart-safe without re-scanning.
CREATE TABLE stage_cursor (
    stage_id TEXT NOT NULL REFERENCES scan_stage(id) ON DELETE CASCADE,
    source TEXT NOT NULL,
    last_seq BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (stage_id, source)
);

-- +goose Down
DROP TABLE stage_cursor;
DROP TABLE stage_output;
ALTER TABLE scan_stage DROP COLUMN inputs;
