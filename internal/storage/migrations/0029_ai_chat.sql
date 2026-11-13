-- +goose Up
-- Persisted AI chat transcript: one row per turn message. The console reloads
-- this on mount so a refresh no longer loses the conversation; only an explicit
-- "清空对话" (DELETE) removes it.
--
-- conversation_id is reserved for multi-conversation support. Today every
-- conversation uses 'default'; adding a picker later is a UI + query change, not
-- a schema migration.
CREATE TABLE ai_chat_message (
    id TEXT PRIMARY KEY,
    conversation_id TEXT NOT NULL DEFAULT 'default',
    role TEXT NOT NULL,
    content TEXT NOT NULL,
    tool_calls TEXT NOT NULL DEFAULT '[]',
    is_error INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL
);
CREATE INDEX ai_chat_message_conv ON ai_chat_message(conversation_id, created_at);

-- +goose Down
DROP TABLE IF EXISTS ai_chat_message;
