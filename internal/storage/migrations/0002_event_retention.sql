-- +goose Up
-- scan_event retention (ADR 0007): the janitor deletes events older than
-- events.retention_days; this index keeps the prune off a table scan.
CREATE INDEX scan_event_created ON scan_event(created_at);

-- +goose Down
DROP INDEX scan_event_created;
