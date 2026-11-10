# internal/core/audit — 安全操作审计条目与 Actor 上下文

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；仓库总览见 [README.md](../../../README.md)。
> 本包零 PD 依赖：只定义审计数据与 context 传递，不 import storage/adapter，也不负责落库。

## Summary

`audit` 定义“谁在何时对哪个对象做了什么、从哪里来”的审计模型：`Entry`（一条审计记录）、`Query`
（读路径过滤）、`Store`（持久化契约），以及把请求主体塞进 `context.Context` 的 `WithActor`/`ActorFrom`。
动作与 Actor 类型用扁平字符串常量表达，便于 grep 与落库。它不负责写库（`internal/storage.AuditRepo` 实现
`audit.Store`）、fire-and-forget 降级（在 `internal/service.AuditService`）和 agent token 校验。

链路位置：REST 鉴权中间件与 `/mcp` gate 通过 `audit.WithActor` 把 principal 放进 context；service 层的
`AuditService.Record` 读出 actor 后写 `audit.Entry`；MCP 工具调用用 `audit.ToolCallDetail` 作为 `Entry.Detail`。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| `audit.go` | Actor 类型、Action 常量、`Entry`/`Query`/`Store`、`WithActor`/`ActorFrom`。 |
| `mcp.go` | MCP 工具调用的结果枚举 `Outcome*` 与结构化详情 `ToolCallDetail`（含 `String()`）。 |

## 对外契约（Use this package）

### Actor 传递：`WithActor` / `ActorFrom`

`WithActor(ctx, actor, kind)`：`actor` 为空时原样返回 ctx；`kind` 为空时默认 `KindUser`。
`ActorFrom(ctx)` 返回 `(name, kind)`；ctx 为 nil 或没有 actor 时回退 `("system", KindSystem)`，
因此后台任务、stdio MCP 与未鉴权本地模式被统一归因为 `system`。类型常量：`KindUser="user"`、
`KindAgent="agent"`、`KindSystem="system"`。

### 记录模型：`Entry`

JSON tag 即 REST 响应契约：`id`、`created_at`、`actor`、`actor_kind`、`action`、`object_type,omitempty`、
`object_id,omitempty`、`detail,omitempty`、`ip,omitempty`。`Detail` 是紧凑的人类可读注释（主体名、变更字段、
渠道类型），**不是**完整请求转储；写入方不得放凭据、响应体或错误原文。

### 动作常量

登录/账号：`ActionLoginSuccess`、`ActionLoginFailed`、`ActionRegistered`、`ActionUserCreated`、
`ActionUserUpdated`、`ActionUserDeleted`。MCP：`ActionMCPTokenIssued`、`ActionMCPTokenRevoked`、
`ActionMCPTokensToggled`、`ActionMCPToolCall`。项目/扫描：`ActionScopeUpdated`、`ActionEgressUpdated`、
`ActionAuthUpdated`、`ActionProjectCreated`、`ActionProjectDeleted`、`ActionScanCreated`、`ActionScanDeleted`。
渠道/代理：`ActionChannelCreated`、`ActionChannelUpdated`、`ActionChannelDeleted`、`ActionProxyCreated`、
`ActionProxyUpdated`、`ActionProxyDeleted`、`ActionProxyDefaultUpdated`、`ActionCaptureUpdated`。
它们都是普通字符串，新增动作无需迁移表结构。

### 读路径与存储契约

`Query` 按 `Action`/`Actor`/`ObjectType`/`ObjectID` 精确匹配，`Since`/`Until` 可选，`Limit`/`Offset` 分页；
REST 读入口是 `GET /api/v1/audit-logs`，仅 `system_admin` 可访问。`Store` 提供 `RecordAudit`、`ListAudit`、
`CountAudit`、`PruneAudit(ctx, before) (int64, error)`；`PruneAudit` 由 `cmd/xlens/main.go` 的保留期清理任务
按 `events.retention_days` 调用，返回删除条数。

### MCP 工具调用详情：`ToolCallDetail`

结果取值 `OutcomeSuccess`/`OutcomeError`/`OutcomeDenied`。JSON 字段：`outcome`、`duration_ms`、
`transport,omitempty`、`session_id,omitempty`、`reason,omitempty`、`params_sha256,omitempty`、
`project_id,omitempty`。`ParamsSHA256` 是固定长度的参数关联哈希而非正文；`ProjectID` 是唯一被复制进审计的
参数值。`String()` 用 `encoding/json` 序列化，刻意不含请求参数、凭据、响应内容与错误文本。

## 状态与生命周期

本包无状态：没有全局变量、goroutine、定时器或缓存。`Entry`/`Query`/`ToolCallDetail` 都是值对象；
审计记录的创建、保留与删除分别由 service 与 storage/清理任务负责。

## 不变量

1. **Actor 归因不可丢**：业务层应优先 `ActorFrom`；缺失时必须是 `system`/`KindSystem`，不能伪造为某个用户。
2. **Detail 不承载敏感数据**：MCP 调用必须走 `ToolCallDetail` 的受限字段，避免凭据/目标数据入审计。
3. **写路径 fire-and-forget**：审计失败不得让被审计操作失败；该语义由 `service.AuditService` 保证。
4. **动作名是持久化数据**：常量值已写入 `xlens_audit_log.action`，只增不改名；读路径必须 system_admin。

## 依赖

- 出：仅标准库 `context`、`time`、`encoding/json`。
- 入：`internal/api/router.go`（中间件写 Actor、REST 读接口）、`internal/mcp/policy.go`（工具调用审计）、
  `internal/service/{audit,scan,proxy,notification,false_positive}.go`、`internal/storage/{audit_repo,store}.go`、
  `internal/storage/mem`、`cmd/xlens/main.go`（清理任务）。
- 红线：不得 import ProjectDiscovery；也不应反向依赖 storage/service。

## 失败模式与日志

- 审计写入失败 → `AuditService.write` 记日志并返回，不向调用方传播错误；清理失败不影响扫描。
- 读路径越权 → API 返回 403（`system_admin role required`），与本包无关。
- 排查线索：`xlens_audit_log` 表的 `action`/`actor`/`created_at`，以及 service 的 slog 键（如 `audit`、`err`）。

## 测试

- 本包无直接测试。建议补 `ActorFrom` 在 nil ctx/空 actor 下的回退、`WithActor` 空 actor 不覆盖已有值、以及 `ToolCallDetail.String` 的字段形状；端到端由 `cmd/xlens/audit_test.go` 与 `internal/mcp/policy_test.go` 覆盖。

## 已知限制与技术债

- Action 是字符串常量而非枚举，编译期无法阻止拼写错误；`Entry.Detail` 是自由文本，结构化程度取决于调用方，且 `Query` 无项目维度（审计日志是全局的）。

## 延伸阅读

- [internal/core 层总览](../README.md)
- [internal/mcp 传输层](../../mcp/README.md)
- [模块地图](../../../docs/module-map.md)
