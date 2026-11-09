-- +goose Up
-- 自定义 CDN 规则：CIDR 与 CNAME 后缀均可识别 provider；扫描器通过
-- CDNService 的内存快照匹配，避免逐结果访问数据库。
CREATE TABLE IF NOT EXISTS cdn_rule (
    id             TEXT PRIMARY KEY,
    provider       TEXT NOT NULL,
    cidrs          TEXT NOT NULL DEFAULT '[]',
    cname_suffixes TEXT NOT NULL DEFAULT '[]',
    enabled        INTEGER NOT NULL DEFAULT 1,
    created_at     TEXT NOT NULL,
    updated_at     TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS cdn_rule_provider ON cdn_rule(provider);
CREATE INDEX IF NOT EXISTS cdn_rule_enabled ON cdn_rule(enabled);

-- +goose Down
DROP TABLE IF EXISTS cdn_rule;
