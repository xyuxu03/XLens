# cmd/xlens — 进程入口：装配依赖、启动 REST/MCP/Web 与辅助子命令

> 分层与依赖红线见 [docs/module-map.md](../../docs/module-map.md)；仓库总览见 [README.md](../../README.md)。
> 本包是**生产服务唯一的 `main`**：只做装配与进程生命周期，不承载业务逻辑；所有入口（REST、MCP、CLI）
> 必须走 `internal/service`，adapter 只允许在这里注入。`cmd/xlens-bench`（开发基准客户端）与
> `cmd/xlens-mergefp`（离线指纹语料合并工具）不是生产进程入口，`make release` 只构建本包。

## Summary

`cmd/xlens` 负责解析子命令与启动 flag、解析运行目录、加载或首次生成配置、初始化日志与 PostgreSQL、
把 ProjectDiscovery 适配器包装成执行器、装配 planner/scheduler/queue/worker/service，然后：
默认启动 Web 控制台（REST + SSE + streamable-HTTP MCP 同端口），或按子命令进入 MCP stdio、
数据库迁移、在线备份、停机恢复、版本输出。它不实现扫描策略、不直接处理 HTTP 业务、不持有 PD 类型跨层。
最重要的函数是 `boot`（环境引导）、`buildRuntime`（依赖装配）与 `runServe`（服务与优雅退出）。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| main.go | 子命令分发、`boot`、`setupLog`、迁移/备份/恢复/账号/Web/MCP、runtime 装配、HTTP 限制与健康/停机 |
| runtime_security_test.go | 请求体 413（含 chunked）与 loopback 判定测试 |
| e2e_pg_test.go | 用内存假执行器在隔离 PostgreSQL schema 上跑通 REST→调度→队列→worker→merger→资产全链路 |
| mcp_e2e_test.go | 进程内 MCP 客户端验证 `/mcp`、`/mcp/core` 六工具面、能力调用与鉴权 |
| audit_test.go | 审计日志写入与查询的 PostgreSQL 端到端 |
| audit_fixes_test.go | 生命周期错误码（409/422）、严格 override 解码、MCP token 与 JWT 鉴权 |
| delete_test.go | 扫描/项目删除语义与 409 保护、级联与通知渠道解绑 |
| viewer_mask_test.go | viewer 角色对 secret 资产与匹配上下文的脱敏 |
| page_watch_pipeline_test.go / page_watch_retention_test.go | page_watch 固定 Recipe 规划与保留策略装配契约 |
| worker_settings_test.go | worker 槽位在 `Run` 前 Load 持久计划、运行中热调、损坏配置启动报错 |

## 对外契约（Use this package）

进程只通过命令行对外暴露契约（无导出 Go 符号）：

| 调用 | 行为 |
|---|---|
| `xlens` / `xlens web` / `xlens --port N` | 启动 Web 模式：REST + SSE + MCP + 内嵌控制台，同一监听地址 |
| `xlens mcp` | 以 MCP stdio 提供同一平台；按架构约定 stdio 不做鉴权 |
| `xlens migrate` | 应用 PostgreSQL goose 迁移后退出（失败 `log.Error` + 退出码 1） |
| `xlens backup --output FILE` | 服务可在线运行；`pg_dump` custom 格式 + `pg_restore --list` 校验 |
| `xlens restore --input FILE` | 要求控制面停止，持有数据目录锁，先做 pre-restore 备份再 `pg_restore` |
| `xlens version` | 打印 `xlens <version.Version>` |
| 未知子命令 | 打印 `usage()` 到 stderr，退出码 2 |

Web 模式 flag：`--config FILE`、`--data-dir DIR`、`--port N`（1–65535，越界退出码 2）、
`--host H`。数据根目录也可用环境变量 `XLEN_DATA_DIR`。`--port/--host` 会改写 `config.Listen`，
拆分失败时回退 `127.0.0.1:8080`。

`boot` 的确定性顺序：`dirs.Resolve(explicit)` → 定位配置（`--config` > `<config>/config.yaml` >
`./config.yaml`）→ 无配置则 `config.WriteDefault`（失败则 `config.Load("")` 用内置默认值）→
若用户未显式指定根目录且 YAML 有 `data_dir`，再 `dirs.Resolve` → `layout.Ensure` →
`setupLog`。配置/目录错误打印到 stderr 并以退出码 1 结束。

`buildRuntime` 的装配顺序：数据目录 flock → `requireDSN` → `storage.ConnectWithOptions`（含
`pg_is_in_recovery` 只读副本拒绝）→ `storage.Migrate`（`migrations_pg`）→ `storage.NewStore` →
`rate.New` + 统一后台 sweep/prune → `queue.New(lease=60s, maxAttempts)` →
`scheduler.New(...).WithCancels/WithFindings` → `asn.New` → sensitive 规则服务 / pagewatch 服务 →
`buildExecutors` → `scheduler.WithCapabilities` → `service.NewEmitFactory` → JWT 账号系统（失败降级，静态 token 仍有效）
→ `worker.New(Slots=workerSlots, LeaseTTL=60s)` → **worker 槽位 `Load`（必须在 `wpool.Run` 前；损坏配置启动失败）**
→ `service.New` → 系统/PoC/指纹/截图/通知/调度服务 → pagewatch runner →
MCP token 服务与策略 → 启动 scheduler、reaper、worker pool。任一关键步骤失败返回 error，
`runServe` 记录 `startup` 后退出码 1。

## 状态与生命周期

`runtime` 持有服务、执行器、rate、`Background`、worker 槽位设置与 `closeFns`。`rt.close` 先取消并等待
全部后台任务（15s 超时，失败不关 DB），再关闭 rate、DB、适配器与实例锁。

`runServe` 监听 SIGINT/SIGTERM；同步 `net.Listen` 使端口错误走统一清理，HTTP Shutdown 与后台 drain
错误显式返回。普通请求体限制 2 MiB，ReadHeader/Read/Idle 分别限时；不设置全局 WriteTimeout，SSE 由
根 Context 取消。`/health` 是 liveness，`/health/ready` 与 `/api/v1/health` 查询真实 DB 就绪状态。
非 loopback 在静态 token 为空且账号认证不可用时拒绝启动。

## 不变量

1. 生产服务只有一个 `main`（`cmd/xlens`）；开发/维护工具（`cmd/xlens-bench`、`cmd/xlens-mergefp`）不得进入发布包。
2. PD 适配器只能在此注入，PD 参数不得越过 `buildExecutors`；`service` 层只接收 `model.Executor`
   与能力接口。
3. 所有入口共享同一条 `planner→scheduler→queue→worker→exec→reduce→merger` 链路；发现策略编译为固定 Recipe，禁止用户自定义 DAG/反馈环。
4. Web 模式下 `/mcp` 与 `/mcp/core` 共用同一 Bearer 鉴权：`rt.mcpTokens.Enabled()` 为假返回 503，
   `auth.MCPPrincipal` 为空返回 401；浏览器 HTML 导航走 `webui.ServeIndex`，不占用 MCP 路由。
5. 静态 `config.token` 始终是 master/Agent 凭据；账号系统初始化失败只降级，不得让静态 token 失效；非 loopback 无两类凭据时必须 fail closed。
6. stdout 保留给 MCP stdio 协议：日志必须写 stderr（`setupLog` 用 `os.Stderr` + 滚动文件）。
7. `vuln_scan` 只有 `resolveNucleiTemplateDirs` 找到 `.yaml/.yml` 时才标记 `vulnConfigured=true`，
   禁止“零模板空成功”。
8. worker 槽位计划在 `wpool.Run` 之前从 PostgreSQL 加载；损坏/越界配置必须让启动失败，禁止静默回退默认值。
9. emit 微批：每个 Job 一个 emitter（256 条 / 1 秒窗口，终态强制 flush）；worker 在 Complete/Fail 前 flush，失败按失败重试、绝不伪装 Complete。生产 Store 的 `WriteFindingBatch` 在单个 PostgreSQL 事务内按 `content_blob→asset→edge→endpoint→observation→scan_event` 落库（批内合并；无批量接口的旧 store 走逐项 fallback），stage 计数仅整批成功后递增，任一步失败整批回滚。executor/capability 契约不变（sensitive 等仍按 `model.EmitFunc` 产出，聚合只发生在 contract emitter）。

## 依赖

- 出（代表性）：`internal/config`、`internal/dirs`、`internal/logging`、`internal/version`、
  `internal/storage`、`internal/service`、`internal/api`、`internal/mcp`、`internal/webui`、
  `internal/auth`、`internal/recon`、`internal/scanner/*`（planner/scheduler/
  queue/worker/exec/reduce/merger/pipeline/target/rate/count/cancel/policy/model）、`internal/adapter/*`（subfinder、dnsx、
  bulkdns、httpx、tlsx、naabu、fingerprintx、katana、nuclei、dictionary、apiextract、
  httpfuzz、mapcidr、asn、takeover、urlhistory、pagefetch、adapterpool）、`internal/capability`、
  `internal/core/{audit,user}`、`internal/discovery`。
- 入：无（进程根）。
- 红线：depguard 要求 `service` 不得 import `adapter`、`api`/`mcp` 不得 import `adapter`/`storage`，
  这些“注入”职责全部由本包承担；发现违例标 P 级。

## 失败模式与日志

- 目录不可写 → `dirs error:` + `--data-dir` 提示，退出码 1。
- 配置 YAML/校验失败 → `config error:`，退出码 1；首次启动生成失败则降级为内置默认值并提示。
- 数据库连接/迁移失败、只读副本 → `startup` 错误日志，退出码 1。
- worker 槽位持久计划损坏 → `load worker settings:` 错误，退出码 1（不静默回退）。
- emit 最终 flush 失败 → 作业按失败重试（`emit flush: ...`），绝不 Complete 未落库的结果；任一批内写失败（含事件）整批回滚。
- nuclei 无模板 → `log.Error("nuclei has NO templates — vuln_scan is disabled")`，能力置为未配置。
- ASN 适配器初始化失败 → `log.Warn("asn resolver disabled")` 并从执行器表删除 `asn_resolve`。
- 账号 secret/token manager 失败 → `log.Warn("account system disabled ...")`，静态 token 继续可用。
- 关键日志键：`xlens boot`、`listen override`、`xlens listening`、`shutting down`、
  `workers did not drain in time`、`schedule fired`、`scan events pruned`。

## 测试

测试统一为 `package main_test`，通过
`newRuntime`/`newRuntimeBuild` 在**隔离 PostgreSQL schema**（`XLENS_TEST_DSN`）上装配真实
scheduler/queue/worker/merger/service 与 `httptest.Server`，执行器一律用
`capabilitytest.FakeResolver`/`FakeGenerator` 等假实现，因此不访问外网、不需要外部二进制。
覆盖：REST 扫描全链路、估算与范围校验、API 鉴权、注册引导、MCP token 控制台流程、web/vuln 发现策略、
MCP 客户端全循环、`/mcp/core` 恰好六个工具、能力调用、MCP HTTP Basic Auth、审计、
删除保护、viewer 脱敏、worker 槽位启动加载与热调。注意测试里的 `runtime` 是
`main_test` 包内类型，与 `main.go` 的 `runtime` 不冲突。

## 已知限制与技术债

- `runMigrate` 只使用 `context.Background()`，不响应 SIGINT。
- 调度器/worker panic 被 recover 后进程继续运行，可能留下不完整状态，只记录堆栈。
- 内嵌控制台在非 `make release` 构建中是占位页（`webui.Placeholder()`），启动日志会提示。

## 延伸阅读

- [internal/config/README.md](../../internal/config/README.md)：配置键、默认值与校验。
- [internal/dirs/README.md](../../internal/dirs/README.md)：运行目录解析。
- [internal/service/README.md](../../internal/service/README.md)：业务编排唯一缝。
- [docs/module-map.md](../../docs/module-map.md)：分层、依赖红线与全部包索引。
