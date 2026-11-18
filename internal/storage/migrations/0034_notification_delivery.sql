-- +goose Up
-- Successful delivery is acknowledged per source event, channel and rendered
-- event type. A failed channel no longer advances the shared source cursor.
CREATE TABLE notification_delivery (
    event_seq INTEGER NOT NULL,
    channel_id TEXT NOT NULL REFERENCES notification_channel(id) ON DELETE CASCADE,
    event_type TEXT NOT NULL,
    delivered_at TEXT NOT NULL,
    PRIMARY KEY (event_seq, channel_id, event_type)
);
CREATE INDEX notification_delivery_channel ON notification_delivery(channel_id, event_seq);

-- +goose Down
DROP TABLE IF EXISTS notification_delivery;
