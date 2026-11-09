-- +goose Up
-- 自定义指纹库（ARL-Next 指纹管理对齐）: name + field + pattern 规则，
-- reduce 阶段在 http_probe 产物的 title/headers/body/server 上匹配，
-- 命中即追加 technology 资产。
CREATE TABLE IF NOT EXISTS fingerprint_rule (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL,
    field      TEXT NOT NULL DEFAULT 'body',
    pattern    TEXT NOT NULL,
    regex      INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS fingerprint_rule_name ON fingerprint_rule(name);

-- +goose Down
DROP TABLE IF EXISTS fingerprint_rule;
