-- +goose Up
-- Notification channels + the notify worker's event cursor (M11).
CREATE TABLE notification_channel (
    id TEXT PRIMARY KEY,
    seq INTEGER NOT NULL UNIQUE,
    name TEXT NOT NULL,
    kind TEXT NOT NULL,
    config TEXT NOT NULL DEFAULT '{}',
    events TEXT NOT NULL DEFAULT '[]',
    enabled INTEGER NOT NULL DEFAULT 1,
    project_id TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE TABLE notification_state (
    id TEXT PRIMARY KEY,
    last_event_seq INTEGER NOT NULL DEFAULT 0
);
INSERT INTO notification_state (id, last_event_seq) VALUES ('notify', 0);

-- +goose Down
DROP TABLE notification_state;
DROP TABLE notification_channel;
