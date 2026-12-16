# internal/api — REST 传输层（`/api/v1`）

> 分层与依赖红线见 [docs/module-map.md](../../docs/module-map.md)；仓库总览见 [README.md](../../README.md)。
> depguard 红线（`api-mcp-thin`）：本包**不得 import `internal/adapter`、`internal/storage`**，
> 一切业务读写必须经过 [`internal/service`](../service/README.md)。现状存在一处违例，见“已知限制”。

## Summary

本包把 service 层暴露为 gin 上的 `/api/v1` REST 接口，覆盖项目与范围、目标解析预览、策略/流水线/调度/通知、
扫描与批次生命周期、资产与端点查询、画像、仪表盘、规则库（Nuclei 模板、指纹、CDN、字典、误报）、
代理池、系统备份与恢复、MCP 令牌与策略以及审计日志。它同时提供三件横切设施：Bearer/JWT 鉴权与
viewer 只读约束、登录限流、以及按角色脱敏。本包**不负责**扫描编排、持久化、适配器调用或任何业务状态机；
这些都在 service/scanner/storage 中。最重要的对外类型是 `Router`，以及 `HTTPAuthGate`、`SecurityHeaders`、
`LoginRateLimit` 三个 gin 中间件。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| router.go | `Router` 定义、`Mount` 全部路由装配、`auth`/`requireSystemAdmin` 中间件、审计归因、通用 `bind`/`response`/`mapError`/查询参数辅助、项目/扫描/资产/端点/画像/用户/MCP 管理 handler |
| basic_auth.go | 运行期可开关的 HTTP Basic 前置门（浏览器控制台），账号来自控制台用户表；对 `Bearer` API/MCP 请求放行；开关与成功凭据短时缓存，避免逐请求查库/Argon2 |
| ratelimit.go | `LoginRateLimit`：开放 auth 端点的失败计数与锁定 |
| security.go | `SecurityHeaders`：CSP、`X-Frame-Options`、`nosniff` 等基线响应头 |
| dashboard.go | 仪表盘总览与全局事件流；viewer 下对事件 secret 值脱敏 |
| system.go | 健康/版本检查（`/system/health`、`/system/version`）；备份/恢复是 CLI 子命令（`backup`/`restore`），不经 REST |
| runtime_settings.go | `/settings/scan` 扫描运行期配置读写 |
| worker_settings.go | `/settings/workers` worker 槽位热调（system_admin 专属；GET 报告当前有效槽位 map，PUT 全量替换；不触碰 policy/QPS/PPS） |
| proxies.go | 出站代理池 CRUD 与平台默认代理 |
| assets_write.go | 资产标签更新与批量删除；viewer 返回脱敏资产 |
| screenshot.go | 资产截图捕获与 PNG 读取 |
| cdn.go | 全局 CDN 规则 CRUD 与测试 |
| false_positive.go | Nuclei 误报黑名单 CRUD |
| nuclei_sync.go | 从 GitHub 下载官方社区模板 zip 到受管模板根目录 |
| rules.go | Nuclei 模板索引/CRUD/启停/导出/DryRun、字典读写预览、指纹库导入导出、Zip 解压防穿越 |
| sensitive.go | `/sensitive/rules`：敏感规则目录 CRUD/启停；project_id 空缺省=全局目录（系统管理员写），项目写 admin，读对所有人开放 |
| page_watch.go | `/page-watches`：监控 CRUD/启停/观测历史；原始正文与 diff 仅 admin（viewer 拒绝），元数据对所有人开放；`/assets/:id/content` 按资产 body_hash 读取共享正文（默认 UTF-8 文本 JSON，`?download=1` 强制 attachment） |
| triage.go | `/assets/triage`：通用 finding 人工状态（GET 读 / PUT 写 admin；重扫不重置由 service 保证） |

## 对外契约（Use this package）

### 装配与路由

`New(svc *service.Services, authSvc *auth.Service) *Router` 创建路由器。可选的 `WithMCPTokens`、
`WithMCPPolicy`、`WithWorkerSettings` 分别注入 MCP 令牌服务、MCP 工具策略与 worker 槽位热调服务；
未注入时相关端点按各自的未配置分支处理（501 或 nil-safe 默认）。
`Mount(e *gin.Engine)` 向引擎一次性注册全部路由（重复调用会因重复路由 panic）。`gin.Recovery`、
`SecurityHeaders`、`HTTPAuthGate` 由 `cmd/xlens` 在 `Mount` 之前全局安装，`Mount` 内只装
`LoginRateLimit` 与 `auth`。

真实路由按下述分组（每个分组只列前缀，不逐条罗列）：

- 开放组 `/api/v1/auth/{login,register,refreshToken,setup-status}`：自带凭据，受 `LoginRateLimit` 保护。
- 认证组 `/api/v1`（任意已认证主体）：`/projects`、`/targets/parse`、`/policies` 与 `/policies/custom`、
  `/pipelines`（内置目录）、`/converters`、`/capabilities`、`/strategies`、`/dashboard/overview`、
  `/events`、`/system/health`、`/system/version`、`/proxies`（只读）、`/settings/proxy-default`（只读）、
  `/schedules`、`/notifications/events`、`/notifications/channels`、`/discoveries`、`/scans`、`/batches`、
  `/assets`（含 `/assets/counts`、`/assets/tags`、`/assets/bulk-delete`、`/assets/:id/graph`、
  `/assets/:id/content`（按 body_hash 读取共享正文；viewer 拒绝，`?download=1` 强制 attachment）、
  `/assets/export` 有界流式导出 CSV/JSON/XLSX、`/assets/triage` 通用 finding 人工状态（viewer 只读）；
  `/sensitive/rules`（敏感规则目录：读对所有人开放；项目写 admin，全局写/启停 system_admin，
  project_id 空缺省即全局目录）、
  `/page-watches`（页面/JS 监控 CRUD 与观测历史；原始正文/`diff` 仅 admin，
  viewer 只能读状态/hash/similarity 元数据）、
  `/endpoints`、`/apis`、`/webapp-apis`、`/profiles/domain`、`/profiles/ip`、`/profiles/cidr`、
  `/profiles/webapp`、`/profiles/service`、`/auth/getUserInfo`、
  `/screenshots`、`/rules/nuclei`、`/rules/fingerprints`、`/rules/false-positives`、
  `/rules/dictionaries`。
- 管理组 `/api/v1`（仅 `system_admin`）：`/users`、`/mcp/{config,policy,tokens,token}`、
  `/mcp/tools/:name`、`/audit-logs`、代理池写操作、`/settings/proxy-default`、`/settings/scan`、`/settings/workers`、`/rules/cdns`、
  `/system/update-check`、`/system/backups`、`/system/restore`。

### 鉴权语义

`Router.auth()` 依次接受：静态 master token（常量时间比较，身份为 `agent`、`RoleAdmin`、`IsAgent=true`）、
控制台 JWT access token（`auth.Service.VerifyAccess`）。两者都没有且未配置账号系统时进入本地宽松模式，
审计 actor 记为 `local`。`viewer` 只允许 `GET/HEAD/OPTIONS`，其余方法返回 403。注意 master token 的
`CanManageUsers()` 为 false，因此管理组（含 MCP 令牌、备份、CDN 规则）只接受控制台 `system_admin` JWT，
不接受 agent 凭据。

### 响应与错误

`response(c, body, err, okStatus)` 在 `err == nil` 时按 `okStatus` 输出 JSON；`body == nil` 且
`okStatus == 204` 时输出空响应。`mapError` 把 sentinel 错误映射为：`model.ErrNotFound`/`user.ErrNotFound`/
`user.ErrMCPTokenNotFound` → 404；`model.ErrConflict`/`user.ErrConflict` → 409；`model.ErrInvalidState` → 409；
`auth.ErrProtected` → 403；`service.IsValidation`/`auth.IsBadRequest` → 422；其余 → 500。`bind` 失败直接
返回 400。列表接口形态不统一：多数返回裸数组，`listAssets` 在 `with_total=1` 时返回
`{items,total,offset,limit}`，备份/事件等返回 `{items,total}`。时间过滤参数接受 RFC3339、`24h` 或 `7d`。

### 脱敏

`secretHidden(c)` 仅在 principal 为 `viewer` 时为真。此时 `listAssets`、`getAsset`、`getAssetGraph`、
`scanResults`、`scanDiff`、`scanEvents` 使用 `asset.MaskedAsset(s)`、`model.MaskedObservations` 或
`asset.MaskSecretValue`；扫描报告使用 `service.WithSecretMasking()`。`admin`、agent 与无认证本地模式看到明文。

## 状态与生命周期

`Router` 持有 `svc`、`authSvc`、`mcpTokens`、`mcpPolicy` 等只读引用   ，构造后不再变更。
`Mount` 每次调用创建一份 `attemptLimiter`（内存 map，10 次失败/5 分钟窗口、锁定 5 分钟，按用户名/邮箱
优先、回退客户端 IP），随引擎生命周期存活。`rules.go` 另有一个包级 `templateCache`（互斥锁保护的模板索引），
被所有 `Router` 实例共享；`nuclei_sync.go` 有包级 `nucleiSyncMutex` 防止并发同步。本包不启动 goroutine，
不持有数据库连接，也没有定时器；审计写入是 fire-and-forget。

## 不变量

1. `auth` 必须在所有业务组之前安装；漏装即等于把扫描/删除接口暴露给未认证调用者。
2. viewer 的只读与脱敏是两道独立闸门：只加方法限制不加脱敏会泄露 secret 资产；只脱敏不加方法限制会允许写入。
3. 管理组必须同时经过 `r.auth()` 与 `requireSystemAdmin()`；后者只认 `RoleSystemAdmin`。
4. `recordAudit`/`recordAuditAs` 绝不能因审计失败中断请求；actor 必须来自 principal 或显式登录名。
5. 本包不得直接 import `internal/adapter`、`internal/storage`；新增能力应先落到 service。
6. Basic Auth 不得拦截带 Bearer 的 `/api/` 与 MCP 流请求，否则同源控制台的 API 调用会全部 401。

## 依赖

- 出：`internal/service`（唯一业务入口）、`internal/auth`（JWT/Principal/MCPTokenService）、
  `internal/config`（仅 `HTTPAuthConfig`）、`internal/core/{asset,audit,user,cdn,fingerprint}`（查询模型与审计）、
  `internal/scanner/model`（错误哨兵与端点模型）、`internal/notify`（通知渠道类型）、
  `internal/mcp`（MCP `Policy` 共享）、`internal/discovery` 与
  `internal/scanner/policy`（规则页的目录/预设展示）、`internal/service/rules`（内置 fuzz 字典）等。
- 入：`cmd/xlens` 装配 `Router` 并挂载；`internal/mcp` 不反向依赖本包。
- 红线：`api-mcp-thin`（depguard 与 `internal/arch` 测试）明确禁止 adapter/storage。api 不得直接 import
  任何 adapter；`rules.go` 对 `discovery`、`scanner/policy` 的直接引用虽未被规则禁止，但同样绕过了 service。

## 失败模式与日志

- service 返回 sentinel 错误时按 `mapError` 转 HTTP 状态；未知错误会把原始错误文本放进 `{"error": ...}`
  返回 500，可能暴露内部细节。
- 可选服务未注入：截图、系统、CDN/误报/指纹、敏感规则（`/sensitive/rules`）、
  页面监控与 triage（`/page-watches`、`/assets/triage`）等 handler 返回 501；MCP 令牌服务为 nil 时多数方法
  走 nil-safe 默认，不会 503（与 `WithMCPTokens` 注释中“503”的说法不符），但 `IssueWithOptions` 在传入
  过期时间时会先解引用 `s.now()`，缺少 nil 保护。
- 写入类 handler 在成功后调用 `recordAudit`，登录/注册用 `recordAuditAs` 记录成功与失败；
  审计内容进入 `internal/core/audit`，本包自身不写 slog，也没有结构化日志键。
- 规则导入/解压失败通过 `ruleMutationError` 统一返回；Zip 路径穿越、符号链接父目录、缺少 YAML
  都会被拒绝（见 `rules_upload_test.go`）。

## 测试

- `basic_auth_test.go`：覆盖 Basic Auth 关闭、挑战、正确/错误凭据、Bearer API 与 MCP 流放行、设置/凭据缓存与配置不完整。
- `ratelimit_test.go`：覆盖失败计数锁定与中间件行为。
- `rules_manage_test.go`：模板源码不截断、空运行时热刷新、DryRun 生成扫描、字典自定义覆盖。
- `rules_upload_test.go`：Zip 解压、Zip Slip/符号链接拒绝、必须含 YAML。
- 没有覆盖 `Mount` 全量路由、viewer 脱敏与审计归因的直接单测；`cmd/xlens` 的 e2e 测试部分覆盖了
  登录与 REST 路径。建议补一张路由/角色矩阵测试。

## 已知限制与技术债

- **P1 依赖违例**：`internal/api/rules.go` 直接 import `internal/adapter/httpfuzz` 读取内置字典，
  违反 `api-mcp-thin`。应把字典读取下沉到 service。
- 现状并非严格“薄”：`rules.go` 承担文件系统读写、模板索引与 DryRun 编排，`nuclei_sync.go` 直接发起
  GitHub 下载并解压；这些都应在 service 中实现。
- `templateCache` 是包级全局，多个 `Router`（测试或嵌入方）会共享缓存，模板根变化时需依赖 key 失效。
- 列表响应形态不统一（裸数组、`{items,total}`、`{items,total,offset,limit}`），前端需逐接口适配。
- 管理组的静态 master token 被排除在外，属于有意设计（防止 agent 铸造 agent），但与“master 全权”的直觉不符。

## 延伸阅读

- [internal/service](../service/README.md)：全部业务编排。
- [internal/mcp](../mcp/README.md)：与 REST 共用 service 的 MCP 传输层。
- [internal/auth](../auth/README.md)：JWT、角色与 MCP 令牌。
- [internal/core/audit](../core/audit/README.md)：审计条目模型。
