# internal/core — 领域模型层总览

> 分层与依赖红线见 [docs/module-map.md](../../docs/module-map.md)；仓库总览见 [README.md](../../README.md)。
> 本层红线：`internal/core/**` 不得 import `github.com/projectdiscovery`（`.golangci.yml` 的
> `core-no-projectdiscovery`）。本层也不 import `internal/storage`、`internal/adapter` 或任何上层包。

## Summary

`internal/core` 是 XLens 的领域模型层，只放“与执行引擎和存储实现无关”的类型、常量与纯逻辑。
它由五个子包组成，各自可被 service/api/mcp/scanner/storage 直接引用。

本层明确不负责：持久化实现（`internal/storage` 提供 SQLite/内存实现并实现本层接口）、
ProjectDiscovery 适配（`internal/adapter`）、扫描调度与执行（`internal/scanner/*`）、
HTTP 传输与权限校验（`internal/api`/`internal/mcp`）。

主链路位置：`internal/scanner/reduce` 产出 `asset.Finding`，`internal/scanner/merger` 调
`asset.Graph.Ingest` 落资产图，并另写 observation；`asset.AssetQuery` 等契约被 `internal/service`
的查询/情报/报告复用。

## 文件清单

本目录本身没有 Go 文件（不存在 `package core`），下表列出各子包的职责入口：
| 子包 | 定位 | README |
|---|---|---|
| `asset` | 资产类型/关系、规范化、ID、作用域、掩码、图摄入与存储/查询契约 | [README](asset/README.md) |
| `audit` | 安全相关操作的审计条目、Actor 上下文与存储契约 | [README](audit/README.md) |
| `cdn` | 用户可维护的 CDN 规则与不可变匹配器 | [README](cdn/README.md) |
| `fingerprint` | 用户可维护的指纹规则库与响应属性匹配 | [README](fingerprint/README.md) |
| `user` | 账号、角色、MCP agent 凭据模型与持久化契约 | [README](user/README.md) |

### asset 图与 observation 模型的关系

两者是**互补的两张表**，不要混用：

- `asset` + `edge` 是“当前状态”的快照：`Graph.Ingest` 对 `(project_id, type, value)` 做 upsert，
  attrs 右覆盖、tags 并集、`first_seen` 保留、`last_seen` 刷新；边同理。它回答“现在有什么”。
- `observation` 是“按扫描/阶段”的追加时间线：由 `internal/scanner/model.Observation` 表达，
  storage 以 `(scan_id, stage_id, subject_type, subject_value, state)` 唯一索引去重并合并 attrs，
  回答“这次扫描在哪一阶段看到了什么”。subject 类型直接复用 `asset.Type`，值也使用规范化后的值。
- 资产是跨扫描的合并结果，observation 不随资产 upsert 删除；`internal/scanner/model.MaskedObservations`
  在 viewer 路径对 secret 的 observation 值调用 `asset.MaskSecretValue`，与资产掩码保持同一规则。

## 对外契约（Use this package）

本层没有统一入口，按需 import 子包：

- `asset.Normalize(typ, raw)`：所有资产值/ID 的唯一规范化入口，失败用 `errors.Is(err, asset.ErrInvalidValue)`。
- `asset.NewGraph(store, log).Ingest(ctx, projectID, scanID, finding)`：图摄入；`Store` 是它的最小依赖。
- `audit.WithActor(ctx, actor, kind)` / `audit.ActorFrom(ctx)`：把请求主体写入/读出 context；无主体时回退
  `("system", audit.KindSystem)`。
- `cdn.NewMatcher(rules).Match(ips, cnames)`：只读快照匹配，可安全并发调用。
- `fingerprint.Match(rules, attrs)`：纯函数，返回命中的规则名列表。
- `user.NewMCPToken()` / `user.HashMCPToken(token)`：MCP token 的生成与哈希。

## 状态与生命周期

本层不持有进程级可变状态。`asset.Graph`、`asset.Scope`、`cdn.Matcher` 构造后只读；
生命周期管理在持有它们的 service（例如 `service.CDNService` 用 `sync.RWMutex` 持有 `*cdn.Matcher`
快照并在规则变更后 `Reload`）。

## 不变量

1. **零 PD**：本层任何文件不得 import ProjectDiscovery；PD 类型只在 `internal/adapter` 内出现，
   跨边界前必须转成本层/capability 类型。
2. **零存储依赖**：本层只声明接口（`asset.Store`、`audit.Store`、`user.Store` 等），实现由 storage 提供。
3. **纯函数优先**：规范化、掩码、匹配、ID 生成不得做 I/O、不得读全局配置、不得依赖时钟以外的外部状态。
4. **可序列化契约稳定**：`asset.Asset`/`Project`/`Edge`、`audit.Entry`、`cdn.Rule`、`fingerprint.Rule`、
   `user.User`/`MCPToken` 的 JSON tag 是对外 API 契约，改动需同步前端与 MCP 客户端。
5. **角色与能力常量只增不改名**：`user.Role*`、`audit.Action*`、`asset.Type*`、`asset.Rel*` 被持久化数据引用。

## 依赖

- 出：本层只依赖标准库与 `golang.org/x/net/idna`（`asset`）；不依赖其它 `internal/...` 包。
- 入：
  - `asset`：`internal/scanner/*`、`internal/service/*`、`internal/api/*`、`internal/mcp/*`、`internal/ai`、`internal/storage/*`。
  - `audit`：`internal/api/router.go`、`internal/mcp/policy.go`、`internal/service/{audit,scan,proxy,notification,false_positive}.go`、`internal/storage/{audit_repo,store}.go`、`cmd/xlens/main.go`。
  - `cdn`：`internal/adapter/{dnsx,httpx}`、`internal/api/cdn.go`、`internal/scanner/reduce`、`internal/service/cdn.go`、`internal/storage`。
  - `fingerprint`：`internal/api/rules.go`、`internal/service/fingerprint.go`、`internal/storage/fingerprint_repo.go`。
  - `user`：`internal/auth/*`、`internal/api/router.go`、`internal/mcp/*`、`internal/storage/*`、`cmd/xlens/main.go`。
- 红线：不得反向依赖 `internal/storage`、`internal/adapter`、`internal/service`、`internal/api`、`internal/mcp`。

## 失败模式与日志

本层基本不写日志，也不吞错误：函数返回带 `ErrInvalidValue`/`ErrNotFound`/`ErrConflict` 等哨兵的 error，
由上层决定记录或降级。唯一例外是 `asset.Graph` 在写关系目标/边失败时用注入的 `*slog.Logger` 记 `Warn`，
不中断主体摄入。审计写入的“永不失败”语义在 `internal/service.AuditService`，不在本层。

## 测试

本层测试都在各子包：`asset` 有 `normalize/scope/mask/graph_test.go`，`cdn` 与 `fingerprint` 各有一个单元测试；`audit`/`user` 无直接测试，建议补 Actor 回退、token 哈希与角色校验。

## 已知限制与技术债

- `internal/core` 自身没有 `doc.go`，读者依赖本 README；子包只靠类型名约定耦合（observation 复用 `asset.Type`），没有编译期约束，`audit`/`user` 也缺少回归测试。

## 延伸阅读

- [asset 模型与图](asset/README.md)
- [internal/capability 能力契约](../capability/README.md)
- [模块地图](../../docs/module-map.md)
