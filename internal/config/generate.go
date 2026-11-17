package config

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
)

// GenerateToken mints a random 24-byte (48 hex characters) master token.
func GenerateToken() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// defaultTemplate is the commented first-run config written to the config
// directory when no config file exists. Keep keys in sync with defaults().
const defaultTemplate = `# XLens 配置（首次启动自动生成）
# 位置优先级：--config > <config 目录>/xlens.yaml > 运行目录 xlens.yaml
# 运行目录（config/data/logs/cache）默认就在可执行文件所在目录下，
# 自包含、可整体搬迁。仅当该目录不可写时才回退到平台标准位置；
# 也可用 --data-dir / XLEN_DATA_DIR / 下方 data_dir 显式指定。

# HTTP 监听地址（REST + SSE + MCP 同端口）
listen: "127.0.0.1:8080"

# 静态 master/Agent 凭据（Web 登录页"访问令牌"输入的就是它；
# 账号密码登录请在首次登录页面注册，或用 xlens user add 创建账号）
token: "%s"

# 可选：控制台与未认证请求的 HTTP Basic Auth（默认关闭，REST/MCP Bearer 不变）。
# 公网部署必须在 HTTPS 反向代理后使用；密码也可用 XLENS_HTTP_AUTH__PASSWORD。
# http_auth:
#   enabled: true
#   username: "operator"
#   password: "replace-with-a-strong-password"
#   realm: "Restricted"

# 运行根目录：留空 = 可执行文件所在目录（config/data/logs/cache 全在其下）；
# 填写则收拢到该路径，例如 data_dir: "./data" 或 "/opt/xlens"
# data_dir: "./data"

log:
  level: "info"
  format: "json"   # json | text

# 数据库：内嵌 SQLite（唯一存储引擎），默认位于 <data 目录>/xlens.db
# database:
#   path: "./data/xlens.db"

# 出站代理与流量捕获已改为平台配置（无 yaml）：代理池在「设置 → 代理」
# 页面增删并设平台默认；项目在 egress_policy.proxy_id 选择代理
# （留空 = 平台默认，"direct" = 直连）；流量捕获代理也在该页面启停。

# DNS 解析直连（环境存在 fake-ip 如 Clash TUN 时必须配置）
# adapters:
#   dnsx:
#     resolvers: ["1.1.1.1", "8.8.8.8"]
`

// WriteDefault generates a first-run config file with a fresh master token.
// O_EXCL makes creation atomic: concurrent first boots can never overwrite the
// winning token. A failed write is removed rather than leaving a partial config.
func WriteDefault(path string) (token string, err error) {
	token, err = GenerateToken()
	if err != nil {
		return "", fmt.Errorf("generate token: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return "", err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	complete := false
	defer func() {
		_ = f.Close()
		if !complete {
			_ = os.Remove(path)
		}
	}()
	if _, err := f.WriteString(fmt.Sprintf(defaultTemplate, token)); err != nil {
		return "", err
	}
	if err := f.Sync(); err != nil {
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	complete = true
	return token, nil
}
