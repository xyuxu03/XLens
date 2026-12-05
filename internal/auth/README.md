# internal/auth — 账号系统、JWT 会话与 MCP 凭据

> 分层与依赖红线见 [docs/module-map.md](../../docs/module-map.md)；仓库总览见 [README.md](../../README.md)。
> 本包只做认证与账号管理，不做 HTTP 路由、权限中间件或审计落库；这些由 `internal/api`、`internal/mcp` 与 `internal/service` 完成。

## Summary

`internal/auth` 实现 XLens 的账号认证面：argon2id 密码哈希、HS256 JWT 的 access/refresh 双 token、登录/刷新/首启注册、用户管理，以及两种 MCP 凭据（配置里的静态 master token 与控制台签发的 `xlens_` token）。对外核心类型是 `Service`（账号与会话）、`TokenManager`（签发/校验）和 `MCPTokenService`（MCP token 生命周期与全局开关）。`Principal` 是认证后的身份载体，供 REST/MCP 中间件做角色判断与审计归属。

本包**不负责** HTTP Basic、viewer 只读的 HTTP 方法检查、MCP 工具级策略或用户数据的持久化；持久化通过 `user.Store` / `user.MCPTokenStore` 注入（生产为 `internal/storage`，测试为 `internal/storage/storagetest`）。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| password.go | argon2id PHC 哈希 `HashPassword` 与常量时间校验 `VerifyPassword`。 |
| token.go | `TokenManager`、`Claims`、access/refresh 签发与类型校验。 |
| service.go | `Service`：注册、登录、刷新、`Principal`、用户管理、`LoadSecret`。 |
| mcp.go | `MCPAuthorized`/`MCPPrincipal`：静态 token、JWT、控制台 MCP token 的统一 Bearer 解析。 |
| mcp_context.go | `WithMCPPrincipal`/`MCPPrincipalFromContext`：把只读身份元数据挂到 MCP 请求 context。 |
| mcp_token.go | `MCPTokenService`：签发/撤销/校验 MCP token，`mcp.enabled` 开关。 |
| *_test.go | 密码、token、登录流、禁用账号、MCP 身份与 token 策略测试。 |

## 对外契约（Use this package）

### 密码

- `HashPassword(password string) (string, error)`：使用 argon2id，参数为 `time=1`、`memory=64*1024 KiB`、`threads=2`、`keyLen=32`、随机盐 16 字节；输出 PHC 字符串 `$argon2id$v=19$m=65536,t=1,p=2$<salt>$<key>`。盐随机，同一密码两次哈希不同。
- `VerifyPassword(hash, password string) bool`：只接受 6 段且算法为 `argon2id`、版本匹配的 PHC；从哈希中读取 m/t/p 与 key 长度（上限 128 字节），重新派生并常量时间比较；任何格式错误返回 `false`，不返回错误。调用方无法区分“格式损坏”和“密码错误”。

### 会话

- `NewTokenManager(secret []byte, accessTTL, refreshTTL time.Duration) (*TokenManager, error)`：`secret` 少于 32 字节报错；`accessTTL <= 0` 回退 2 小时，`refreshTTL <= 0` 回退 7 天（与 `internal/config` 的 `auth.access_ttl`/`auth.refresh_ttl` 默认值一致）。
- `Mint(u *user.User) (access, refresh string, err error)`：签发类型分别为 `access`/`refresh` 的 HS256 JWT；claims 含 `uid`、`name`、`role`、`typ`，以及 `sub`/`iat`/`nbf`/`exp`。
- `Parse(token, wantType string) (*Claims, error)`：限制 HMAC 签名算法、要求 `exp`、校验 `typ` 必须等于期望类型；算法/类型/过期任一失败都返回错误。
- `Service.Login(ctx, username, password)`：username 会 `TrimSpace` 并转小写。空用户名或空密码直接 `ErrInvalidCredentials`；账号表为空返回 `ErrNoUsers`；用户不存在或密码错误统一返回 `ErrInvalidCredentials`（不泄露账号是否存在）；密码正确但账号被禁用返回 `ErrUserDisabled`。成功后 `Mint` 并尽力更新 `last_login_at`，更新失败只记 `slog` Warn。
- `Service.Refresh(ctx, refreshToken)`：必须传 refresh 类型；解析失败或用户查不到统一 `ErrInvalidCredentials`；禁用账号返回 `ErrUserDisabled`；成功返回新的 access/refresh 对。
- `Service.Register(ctx, username, password)`：仅用于首启引导。若已存在 `system_admin`，返回 `ErrRegistrationClosed`；否则校验用户名/密码（8~128 字节）并写入，仓储在事务内把第一个账号设为 `system_admin`。注册成功后直接返回会话。
- `Service.VerifyAccess(token)`：解析 access token 并返回 `Principal{Kind: claims.Role, UserID, Username}`；任何解析失败统一 `ErrInvalidCredentials`。**不在每次请求时回查 `disabled`**，禁用只在登录/刷新时拦截。

### 用户管理

- `CreateUser(ctx, username, password, role)`、`SetPassword(ctx, id, password)`、`SetRole(ctx, id, role)`、`SetDisabled(ctx, id, disabled)`、`List`、`Get`、`GetByName`、`Count`。
- 角色仅 `system_admin`、`admin`、`viewer`（`user.Role.Valid`）；非法角色与短密码返回 `*BadRequestError`，用 `IsBadRequest(err)` 判断。
- `SetRole` 禁止把 `system_admin` 降级；`SetDisabled(true)` 禁止禁用 `system_admin`；两者返回 `ErrProtected`。提升为 `system_admin` 允许。
- `Principal.Admin()` 对 `admin`/`system_admin` 为真；`CanManageUsers()` 仅 `system_admin` 为真。`UserInfoFor` 把非 viewer 映射为 `R_SUPER`，viewer 映射为 `R_USER`，`Buttons` 恒为空切片。

### 密钥

- `LoadSecret(configured, dataDir string)`：`configured` 非空时必须至少 32 字符，原样返回；为空时读取 `<dataDir>/auth-secret`（至少 32 字节则复用），否则生成 32 字节随机数、base64 编码并以 `0600` 写入、目录 `0700`。这样重启后会话仍可验证。配置键为 `auth.jwt_secret`。

### MCP 凭据

- `MCPAuthorized(header, master, s, tokens)` / `MCPPrincipal(...)`：从 `Authorization: Bearer ...` 解析。master 非空时用常量时间比较；否则尝试 `Service.VerifyAccess`，viewer JWT 被拒绝；再尝试形如 `user.MCPTokenPrefix`（`xlens_`）的控制台 token。全部失败返回 `nil`。当 master、`Service`、`MCPTokenService` 都未配置时，返回本地管理员 `{Kind: admin, IsAgent: true, Username: "local"}`。
- 静态 master token 的配置键是顶层 `token`（`internal/config.Config.Token`），不是 `auth.*`。
- `MCPPrincipalFromContext` 返回防御性副本；未认证的 stdio/旧嵌入方保持本地管理员行为。
- `NewMCPTokenService(store user.MCPTokenStore)`：默认 `enabled=true`；若 store 也实现 `GetSetting`/`SetSetting`，则把开关持久化到 `mcp.enabled`（`SettingMCPEnabled`），每次 `Enabled()` 重新读取设置，写失败时回退内存值。
- `Issue(ctx, name)` / `IssueWithOptions(ctx, name, IssueOptions)`：生成明文并只持久化 SHA-256 哈希；默认名 `mcp`；`ExpiresAt` 必须在未来；`AllowedTools` 为 `nil` 表示继承全局策略，非 nil 空切片表示拒绝所有工具。策略写入失败会删除刚创建的 token。
- `AuthorizeToken`：按哈希查找，拒绝 disabled、已过期或不存在；成功后刷新 `last_used_at`。`Revoke` 按 id 删除，找不到返回 `user.ErrMCPTokenNotFound`。`ErrMCPDisabled` 由 `internal/mcp` 的全局开关复用。

## 状态与生命周期

`Service` 只持有注入的 `user.Store`、`*TokenManager`、`*slog.Logger` 与可替换时钟；无后台任务。`TokenManager` 只持有密钥与 TTL。`MCPTokenService` 额外持有 `sync.RWMutex` 保护的 `enabled` 布尔值，以及可选的设置存储。三者生命周期都由 `cmd/xlens` 创建并注入；本包不关闭任何资源。

## 不变量

1. 密码明文永不落库，只存 PHC 哈希；任何新哈希必须保留 PHC 中的参数，以便未来参数升级后旧哈希仍可校验。
2. access 与 refresh 必须靠 `typ` 区分，`Parse` 必须同时校验类型与过期时间，否则 refresh 可被当作 access 使用。
3. 登录失败对“用户不存在”“密码错误”必须返回同一个 `ErrInvalidCredentials`，避免账号枚举。
4. `system_admin` 是硬保护角色，不能被禁用或降级；绕过 `SetRole`/`SetDisabled` 直接写仓储会破坏该保证。
5. `MCPTokenService` 只存哈希；撤销与策略更新按 token id 生效，明文只在签发响应中出现一次。
6. 首启注册的“唯一 system_admin”由仓储事务保证，不能改成先查后写的非原子流程。

## 依赖

- 出：`internal/core/user`（账号、角色、MCP token 类型与接口）。生产代码不 import `internal/storage`。
- 入：`cmd/xlens` 构造 `Service`/`TokenManager`/`MCPTokenService`；`internal/api` 使用 `VerifyAccess`、`Login`、`Register`、`Refresh` 与 `Principal`；`internal/mcp` 使用 `MCPPrincipal` 与 `SettingMCPEnabled`。
- 红线：`internal/api`/`internal/mcp` 不得直接 import `internal/storage`；本包自身不违反。

## 失败模式与日志

唯一日志点是 `Login`/`Register` 的 `TouchLogin` 失败，`slog.Warn("touch login failed", "user", ..., "err", ...)`；登录失败、token 解析失败不记日志，由 HTTP/MCP 层决定审计。典型失败：密钥过短（`NewTokenManager`/`LoadSecret` 返回错误）、token 过期/类型错误、账号禁用、注册关闭、MCP token 过期或撤销。所有错误大多已收敛为哨兵值，便于上层映射 401/403/409。

## 测试

- `password_test.go`：PHC 前缀、错误密码、垃圾哈希、盐随机性。
- `token_test.go`：签发/解析、类型不匹配、过期、错误密钥。
- `service_test.go`：空账号表、登录、刷新、禁用、用户管理校验、角色映射。
- `mcp_token_test.go` 与 `mcp_context_test.go`：token 签发/撤销/过期、身份上下文不可变。
- 无直接测试：`LoadSecret` 的持久化与权限、并发首启注册、旧 token 在密码修改后的行为；建议补。

## 已知限制与技术债

- 没有 token 黑名单或会话版本号：禁用账号或改密码后，已签发的 access token 在过期前仍可通过 `VerifyAccess`；这是当前设计接受的短 TTL 取舍。
- `Refresh` 不检查账号角色是否已被降级后重新签发旧角色？实际会从数据库读取 `user.User` 后重新 `Mint`，因此角色取当前值；但 access token 的角色仍是签发时快照。
- `VerifyPassword` 对任意格式错误一律 `false`，无法诊断哈希损坏。
- MCP token 使用无盐 SHA-256；安全性依赖 24 字节随机明文的高熵，不是密码哈希。
- 没有登录限流、失败计数或锁定；防爆破依赖外层网关。

## 延伸阅读

- [internal/storage](../storage/README.md)：账号与 token 的 PostgreSQL 持久化（`user.Store`/`user.MCPTokenStore` 的生产实现）。
- `internal/storage/storagetest`：认证测试使用的隔离 PostgreSQL 实例。
- [docs/module-map.md](../../docs/module-map.md)：分层与 depguard 红线。
