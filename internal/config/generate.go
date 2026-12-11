package config

import (
	"fmt"
	"os"
	"path/filepath"
)

// defaultTemplate is the commented first-run config written to
// <data>/config.yaml when no config file exists. Keep keys in sync with
// defaults().
const defaultTemplate = `# XLens 配置（首次启动自动生成）
# 本文件位置固定为 <data>/config.yaml（默认 <可执行文件目录>/data/config.yaml）。
# 运行根目录可用 --data-dir 指定；规则、日志、缓存都在 data/ 下，自包含、可整体搬迁。

# HTTP 监听地址（REST + SSE + MCP 同端口）
listen: "127.0.0.1:8080"

# 首次部署：打开 Web 控制台注册第一个管理员账号（system_admin 存在后
# 注册接口自动关闭）。Agent 访问请在控制台「设置 → MCP」签发 MCP token。

log:
  level: "info"
  format: "json"   # json | text

# 数据库：PostgreSQL 是唯一生产存储引擎（单进程 + 单实例 PG）。
# 直接填 host/port/user/password/dbname，连接串（DSN）会自动生成；
# 密码只写在本文件，生产环境请限制文件权限为 0600。
# database:
#   host: "127.0.0.1"
#   port: 5432
#   user: "xlens"
#   password: "replace-me"
#   dbname: "xlens"
#   sslmode: "disable"      # 远程/TLS 用 require 或 verify-full
#   max_open_conns: 16
#   max_idle_conns: 8
#   conn_max_lifetime: 30m
#   # 高级用法：也可直接给完整连接串（优先于上面的结构化字段）
#   # dsn: "postgres://xlens:replace-me@127.0.0.1:5432/xlens?sslmode=disable"

# 出站代理与流量捕获已改为平台配置（无 yaml）：代理池在「设置 → 代理」
# 页面增删并设平台默认；项目在 egress_policy.proxy_id 选择代理
# （留空 = 平台默认，"direct" = 直连）；流量捕获代理也在该页面启停。

# DNS 解析直连（环境存在 fake-ip 如 Clash TUN 时必须配置）
# adapters:
#   dnsx:
#     resolvers: ["1.1.1.1", "8.8.8.8"]
`

// WriteDefault generates a first-run config file. O_EXCL makes creation
// atomic: concurrent first boots can never overwrite the winning config.
// A failed write is removed rather than leaving a partial config.
func WriteDefault(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	complete := false
	defer func() {
		_ = f.Close()
		if !complete {
			_ = os.Remove(path)
		}
	}()
	if _, err := f.WriteString(defaultTemplate); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("sync config: %w", err)
	}
	complete = true
	return nil
}
