# internal/mcp — MCP 传输层（`/mcp/core`、`/mcp`、stdio）

> 分层与依赖红线见 [docs/module-map.md](../../docs/module-map.md)；仓库总览见 [README.md](../../README.md)。
> depguard 红线（`api-mcp-thin`）：本包不得 import `internal/adapter`、`internal/storage`；
> 所有工具必须调用 [`internal/service`](../service/README.md)，与 REST 拥有完全相同的权限，不存在扫描旁路。

## Summary

本包把 service 层暴露为 Model Context Protocol 服务，提供三个入口：`/mcp/core` 只注册六个侦察任务工具，
`/mcp` 注册包含这六个在内的全部 28 个工具（面向高级用户/既有集成），`xlens mcp` 子命令走 stdio。
包的职责仅限传输与协议适配：工具参数映射、输出信封、基于 catalog 的工具开关、viewer/令牌工具白名单校验、
调用审计。它**不负责**扫描编排、策略规划、资产入库或权限系统的实现，这些都在 service、scanner 与 auth 中。
最重要的类型是 `Policy` 与 `ToolDescriptor`，最重要的函数是 `NewServerWithPolicy`、`CoreHTTPHandlerWithPolicy`
和 `Catalog`。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| server.go | `ServerName`、`NewServerWithPolicy`/`NewCoreServerWithPolicy`、HTTP 与 stdio handler 构造；按 catalog 顺序注册各组工具 |
| catalog.go | `ToolDescriptor` 与唯一事实来源 `toolCatalog`；`Catalog`/`LookupTool`/`catalogTool` 提供名称、描述、只读注解 |
| policy.go | `Policy` 全局/逐工具开关、持久化、`Middleware` 拦截 `tools/call`、viewer/白名单校验与调用审计 |
| context.go | 传输类型常量 `TransportHTTP`/`TransportStdio` 与 `WithTransport` |
| tools_recon.go | `/mcp/core` 的六个侦察工具及模式/速率映射、项目自动选择、批次结果聚合 |
| tools_scan.go | 项目 CRUD、`discover_assets`/`create_scan`/`capability_run`、扫描查询与取消；`toolOut`/`listOut` 输出适配 |
| tools_query.go | 资产图查询：总览、分页搜索、图、画像、端点搜索；紧凑字符串与 `verbose` 语义 |
| tools_intel.go | 情报层：`get_target_card`、`list_findings`、`list_high_value_targets` |
| tools_meta.go | `list_strategies`、`list_capabilities`、`list_pipelines`（仅内置模板）、`list_proxies` |

## 对外契约（Use this package）

### 入口与传输

- `NewServerWithPolicy(svc *service.Services, version string, policy *Policy) *mcp.Server`：完整 28 工具服务；
  `policy == nil` 时内部 `NewPolicy(svc)`。
- `NewCoreServerWithPolicy(...)`：只注册 `registerReconTools`，即 `/mcp/core` 的六个工具。
- `HTTPHandlerWithPolicy(...)` / `CoreHTTPHandlerWithPolicy(...)`：streamable-HTTP handler；会把
  `WithTransport(ctx, TransportHTTP)` 注入请求上下文。鉴权不在本包，由 `cmd/xlens` 的外层 gin 路由完成。
- `ServeStdioWithPolicy(ctx, svc, version, policy)`：stdio 传输，按架构约定不做认证，直到 stdin 关闭。
- `WithTransport(ctx, transport)`：标注 `http`/`stdio`，仅用于审计 detail。

### 工具清单

`/mcp/core` 六工具：`recon_start`、`recon_wait`、`recon_status`、`recon_results`、`asset_profile`、`recon_stop`。
其中 `recon_start` 用 `mode=quick|standard|deep` 决定采集深度、`rate=slow|normal|fast` 决定速度，省略
`project_id` 时自动创建/复用精确范围的项目；多目标会扇出为 batch 并返回统一 `run_id`。

`/mcp` 的其余 22 个高级工具：

- 项目：`create_project`、`list_projects`、`delete_project`（默认关闭；需显式开启工具开关，令牌 `AllowedTools` 仍按白名单继续约束）
- 扫描：`discover_assets`、`create_scan`、`capability_run`、`get_scan`、`wait_scan`、`list_scans`、`cancel_scan`
- 查询：`search_assets`、`get_asset_overview`、`get_asset_graph`、`get_profile`、`search_endpoints`
- 情报：`get_target_card`、`list_findings`、`list_high_value_targets`
- 元信息：`list_strategies`、`list_capabilities`、`list_pipelines`（仅内置模板）、`list_proxies`

`Catalog()` 返回按注册顺序排列的副本；`LookupTool(name)` 返回 `(ToolDescriptor, bool)`。catalog 是注册、
策略和文档的唯一来源，`catalogTool` 在名称缺失时会 panic，`toolByName` 对重复项与非法条目也会 panic。

### 输出信封与 verbose

`toolOut(v, err)` 把 `(值, 错误)` 适配为 SDK 的结果契约：业务错误作为 tool error 返回给 agent；
`service.ErrConfirmationRequired` 被刻意当作正常值返回，以便 agent 看到超预算估算后补 `confirm=true`。
`listOut(key, v)` 把列表包成 `{key: [...]}` 对象，避免严格客户端拒绝裸 JSON 数组，nil 列表输出 `[]`。
分页工具统一返回 `{items,total,offset,limit,has_more}`。`search_assets`、`search_endpoints`、`get_profile`
默认输出紧凑字符串（如 `https://x [200]`、`[high] CVE-…`、`GET /admin [403] (auth)`），传 `verbose=true`
才返回完整资产/端点记录。若上下文里出现 viewer principal（外层闸门本会拒绝 viewer JWT，这里是防御性处理），
输出前会经过 `asset.MaskedAssets` 脱敏。

### 鉴权与策略

HTTP 入口由 `cmd/xlens` 的 `mountMCP` 统一把关：浏览器 HTML 导航交给控制台，协议请求先检查全局开关
（`MCPTokenService.Enabled()`，底层键 `mcp.enabled`），再用 `auth.MCPPrincipal` 解析 Bearer。可接受三种凭据：
静态 master token（身份 `agent`）、控制台 JWT（viewer 被拒绝，因为 MCP 暴露写工具和未脱敏证据）、
控制台签发的 MCP 令牌（`mcp:<name>`，可带 `AllowedTools` 与过期时间）。解析结果通过
`auth.WithMCPPrincipal` 与 `audit.WithActor` 注入上下文。stdio 不做认证。

`Policy.Middleware()` 是唯一的 `tools/call` 接收拦截器，集中处理：全局开关、逐工具开关
（设置键 `mcp.tool.<name>.enabled`）、viewer 禁止 `Mutating` 工具、令牌 `AllowedTools` 白名单、耗时与
结果统计、审计。审计只记录参数 SHA-256、`project_id`、传输、会话 ID、结果与耗时，**从不记录参数正文**。

## 状态与生命周期

`Policy` 持有 `service.SettingsStore` 与 `service.AuditService`，用 `sync.RWMutex` 保护全局与逐工具开关；
有持久化时以设置存储为准，无持久化时退化为进程内状态。`NewPolicy` 从 `svc.RuntimeSettings()` 与
`svc.Audit` 构造；REST 侧通过 `WithMCPPolicy` 共享同一实例，因此控制台改开关可即时生效。HTTP handler 每次
构造时创建一个 `mcp.Server`；`recon_wait` 在调用内以 2 秒间隔轮询，直到终端/核心完成/超时或 ctx 取消。
本包不启动后台 goroutine、不持有文件或数据库连接。stdio 进程随 stdin 关闭退出。

## 不变量

1. `toolCatalog` 与 `register*` 调用必须一一对应且顺序一致；`TestCatalogMatchesRegisteredTools` 守护这一点。
2. 每个工具必须有非空描述，且 `ReadOnly` 与 `Mutating` 互斥；否则 `toolByName` 初始化 panic。
3. 所有扫描/发现类工具必须走 `svc.Scans.Create`/`svc.Batches.Create`，不得绕过 planner→scheduler 主链路。
4. viewer 只能调用只读工具；令牌白名单非 nil 时必须显式包含工具名。
5. 审计详情不得包含原始参数；`safeArgumentMetadata` 只允许哈希与 `project_id`。
6. `/mcp/core` 只能注册六个 recon 工具；高级工具留在 `/mcp`。

## 依赖

- 出：`internal/service`（全部业务）、`internal/auth`（Principal/MCP 上下文/设置键）、
  `internal/core/{asset,audit,user}`（资产模型、审计动作与角色）、`internal/scanner/model`（错误与端点查询）、
  `internal/scanner/target`（项目自动选择的域名/CIDR 判定）。
- 入：`cmd/xlens` 构造 HTTP/stdio handler；`internal/api` 共享 `mcp.Policy` 管理工具开关。
- 红线：不得 import `internal/adapter`、`internal/storage`。测试使用 `internal/storage/storagetest`
  提供的隔离 PostgreSQL 实例（仓库根 `.xlens-test-dsn` 未设置时显式跳过；正式路径未使用 storage）。

## 失败模式与日志

- 全局关闭：返回 `ErrMCPDisabled`（`auth.ErrMCPDisabled`）；工具关闭：`ErrToolDisabled`；
  viewer 写工具：`ErrViewerReadOnly`；未知工具开关：`ErrUnknownTool`。四种都作为 tool error 交给 agent。
- 审计通过 `service.AuditService.Record` 落 `audit.ActionMCPToolCall`，denied 原因记为
  `global_disabled`、`tool_disabled`、`viewer_read_only`、`token_tool_denied`，并记录 `OutcomeDenied`。
- 参数缺失（如 `targets is required`、`run_id is required`）以普通错误返回；非法 mode/rate/view/capability
  会返回带可选值的错误字符串。
- 本包不写 slog；排查依赖审计记录与上层 HTTP 状态码（未认证 401、MCP 关闭 503）。

## 测试

- `policy_test.go`：catalog 与已注册工具一致、策略跨实例持久化、viewer/白名单/开关与审计、HTTP 传输上下文。
- `recon_test.go`：紧凑资产格式、capability→pipeline 映射、核心阶段、mode/rate 映射。
- 未覆盖：全部工具的参数校验与真实 service 行为（依赖 `cmd/xlens` 的 e2e）。建议补一个工具级冒烟矩阵。

## 已知限制与技术债

- `catalog.go` 中 `recon_wait` 描述写“max 300s per call”，而 `tools_recon.go` 实际默认 900 秒、上限 3600 秒，
  文档与实现不一致（现状以实现为准）。
- 工具名称与描述直接暴露给 agent，缺少版本化；修改描述会改变提示契约。
- `get_scan` 的 `progress.findings` 表示该 run 入库的资产记录数而非漏洞数，catalog 已用长描述纠正，易被忽略。
- 测试通过 `internal/storage/storagetest`（隔离 PostgreSQL schema，未设仓库根 `.xlens-test-dsn` 时跳过）获得存储，未来若收紧 depguard 到 test 文件需改造。

## 延伸阅读

- [internal/service](../service/README.md)：工具背后的业务编排。
- [internal/api](../api/README.md)：共享 MCP 策略与控制台管理接口。
- [internal/auth](../auth/README.md)：`MCPPrincipal` 与令牌模型。
- [internal/core/audit](../core/audit/README.md)：`ToolCallDetail` 与审计动作。
