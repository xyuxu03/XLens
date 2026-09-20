-- +goose Up
-- Stage feedback policy (SAN feedback loop, architecture §5.4): a settled
-- stage with feedback enabled re-opens for another round when a feedback
-- edge yields new upstream records, bounded by max_rounds / budget.
ALTER TABLE scan_stage ADD COLUMN feedback jsonb;

-- +goose Down
ALTER TABLE scan_stage DROP COLUMN IF EXISTS feedback;
