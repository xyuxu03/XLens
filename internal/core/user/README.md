# internal/core/user — 账号、角色与 MCP 凭据模型

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；仓库总览见 [README.md](../../../README.md)。
> 本包零 PD 依赖：只定义账号/MCP token 数据与持久化契约，不 import storage，也不负责密码哈希与鉴权。

## Summary

`user` 定义控制台账号模型（`User`、`Role`）与 MCP agent 凭据模型（`MCPToken`），以及两组持久化接口
`Store`（账号）与 `MCPTokenStore`（token），并提供 token 生成/哈希纯函数 `NewMCPToken`、`HashMCPToken`、
`IsMCPTokenHash`。它不负责 argon2id 哈希与校验（`internal/auth`）、JWT 会话、登录限流、REST 权限中间件
和 SQLite 实现。链路位置：`internal/auth` 的登录/注册与 `/mcp` gate 读取本包契约，`cmd/xlens` 注入实现。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| `user.go` | `Role` 常量与 `Valid`、`User`、`ErrNotFound`/`ErrConflict`、`Store` 接口。 |
| `mcptoken.go` | `MCPTokenPrefix`、`MCPToken`、`MCPTokenStore`/`MCPTokenPolicyStore`、token 生成/哈希函数。 |

## 对外契约（Use this package）

### 角色：`Role` 与 `(*Role).Valid()`

`RoleSystemAdmin = "system_admin"` 拥有用户管理权且不可被禁用/降级；`RoleAdmin = "admin"` 拥有完整扫描权限；
`RoleViewer = "viewer"` 只读（由 REST 中间件强制）。`Valid()` 仅接受这三个值；“不可禁用/降级”是业务规则，
由 `internal/auth`/service 执行，本包只提供枚举。

### 账号模型：`User`

JSON 契约：`id`、`username`、`role`、`disabled`、`created_at`、`last_login_at,omitempty`。
`PasswordHash` 的 tag 是 `json:"-"`，**永不进入 API 响应**；其值为 argon2id PHC 字符串，明文不出 auth 服务。

### 账号存储契约：`Store`

`CreateUser`、`GetUser`、`GetUserByName`、`ListUsers`、`UpdateUserPassword`、`UpdateUserRole`、
`SetUserDisabled`、`TouchLogin`、`CountUsers`、`RegisterUser`、`HasSystemAdmin`。`RegisterUser` 必须在一个
事务里完成“首个账号为 system_admin、其余为 viewer”的原子赋值，并**忽略调用方传入的 Role**；
`HasSystemAdmin` 用于首启检测。哨兵错误：`ErrNotFound`、`ErrConflict`。

### MCP 凭据模型：`MCPToken`

`MCPTokenPrefix = "xlens_"` 标识控制台签发的 token（静态 master token 无前缀，gate 据此分流）。
JSON 契约：`id`、`name`、`created_at`、`last_used_at,omitempty`、`allowed_tools`、`expires_at,omitempty`、
`disabled`。`AllowedTools` 的三态语义是硬约定：`nil` = 允许全部；非 nil 空切片 = 拒绝全部；非空列表 = 白名单。

### token 生成与哈希

- `NewMCPToken() (plaintext, hash string, err error)`：24 字节 `crypto/rand` + `base64.RawURLEncoding`，
  加 `xlens_` 前缀；返回明文与 `HashMCPToken(plaintext)`，明文只在此刻可见。
- `HashMCPToken(token string) string`：hex 编码的 SHA-256；`IsMCPTokenHash(s)` 判断是否 64 位十六进制。

### MCP token 存储契约：`MCPTokenStore` 与 `MCPTokenPolicyStore`

`CreateMCPToken(ctx, id, name, tokenHash, createdAt)`、`ListMCPTokens`（不返回 hash）、`DeleteMCPToken`、
`TouchMCPToken(ctx, tokenHash, at)`（best-effort）、`CountMCPTokens`、`ValidateMCPToken(ctx, tokenHash)`
（`/mcp` gate 解析路径）。`MCPTokenPolicyStore` 是可选扩展，用于更新 `allowed_tools`/`expires_at`/`disabled`；
未实现时该能力降级。`ErrMCPTokenNotFound` 表示 id/hash 不存在。

## 状态与生命周期

本包无状态：不持有缓存、连接或 goroutine。token 的签发/吊销/最后使用时间由 `internal/auth.MCPTokenService`
与 storage 维护；本包函数每次调用都独立生成随机值。

## 不变量

1. **只存哈希**：`MCPTokenStore` 只接受 `HashMCPToken` 的输出；明文在签发响应后不可恢复。
2. **`PasswordHash` 不出 JSON**：保持 `json:"-"`，任何自定义序列化都不得暴露。
3. **`AllowedTools` 三态不可混淆**：把“拒绝全部”的空切片写成 nil 会变成“允许全部”，是安全缺陷。
4. **`RegisterUser` 的 Role 由存储决定**：调用方不得依赖自己传入的角色；首个账号自动 system_admin。
5. **角色与前缀/哈希格式是持久化协议**：`xlens_user.role` 字符串、`xlens_` 前缀、64 位 hex SHA-256 一旦改动，
   历史数据与已签发 token 会同时失效。

## 依赖

- 出：标准库 `context`、`crypto/rand`、`crypto/sha256`、`encoding/base64`、`encoding/hex`、`errors`、`time`。
- 入：`internal/auth/*`、`internal/api/router.go`、`internal/mcp/*`、`internal/storage/{user_repo,mcp_token_repo,store}.go`、
  `internal/storage/mem`、`cmd/xlens/main.go`。
- 红线：不得 import ProjectDiscovery；不得反向依赖 auth/storage。

## 失败模式与日志

- 重复用户名 → storage 返回 `ErrConflict`，auth 转为 409；不存在 → `ErrNotFound`，转为 404。
- 随机源失败 → `NewMCPToken` 返回 error，调用方必须中止签发，不得返回空 token。
- token 不存在/吊销/过期 → `ValidateMCPToken` 返回 `ErrMCPTokenNotFound` 或由行内 `Disabled`/`ExpiresAt` 判定，
  gate 返回 401。本包不写日志。

## 测试

- 本包无直接测试。建议补 `Role.Valid` 全枚举、`NewMCPToken` 前缀/长度/唯一性、`HashMCPToken` 稳定性、`IsMCPTokenHash` 正反例与 `AllowedTools` 三态往返；行为由 `internal/auth/*_test.go` 与 storage 测试间接覆盖。

## 已知限制与技术债

- `user.go` 与 `mcptoken.go` 各有一份 package 注释，`go doc` 只取其一；角色约束依赖调用方，`Store` 也未包含删除用户的方法（现状如此）。

## 延伸阅读

- [internal/core 层总览](../README.md)
- [internal/auth 账号系统](../../auth/README.md)
- [internal/mcp 传输层](../../mcp/README.md)
- [模块地图](../../../docs/module-map.md)
