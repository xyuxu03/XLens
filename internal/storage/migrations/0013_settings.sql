-- +goose Up
-- Runtime settings overrides (架构重心: 全局配置可运行时可改)。Settings
-- 表是简单的 KV 覆盖层：值存在这里时优先于 xlens.yaml 的静态配置，
-- 重启保留。空值/删除 = 回退到 yaml。首个覆盖项是 proxy.url（全局出网
-- 代理），设置页可改、新扫描立即生效。
CREATE TABLE settings (
    key        TEXT PRIMARY KEY,
    value      TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

-- +goose Down
DROP TABLE IF EXISTS settings;
