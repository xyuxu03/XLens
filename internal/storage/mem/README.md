# internal/storage/mem — 进程内内存持久化实现

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；上层 SQLite 实现见 [internal/storage](../README.md)。
> 本包是测试用内存实现，不是生产存储；不要把内存状态当作跨进程事实来源。

## Summary

`mem` 用一组受 `sync.RWMutex` 保护的 map 实现扫描核心所需的持久化接口，语义尽量对齐 `internal/storage` 的 SQLite 实现：资产/边合并、作业去重与租约、观察时间线、事件游标、目标游标、账号与 MCP token、策略/流水线/调度/通知、CDN/误报、设置与代理。入口是 `New() *Store`；AI 运行与洞察由独立的 `NewAIStore() *AIStore` 提供，避免扩大中心测试 Store。

本包**不负责** SQL 编译、迁移、外键级联或跨进程并发；也**不实现**仪表盘聚合与指纹规则。它当前只被测试代码引用（`cmd/xlens`、`internal/service`、`internal/scanner/*`、`internal/api`、`internal/mcp` 等的 `_test.go`），生产装配只使用 `internal/storage`；虽然设计上可用于最小运行，但不要把它当作可降级的生产存储。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| mem.go | `Store` 定义、`New`、全部核心仓储方法与克隆辅助。 |
| ai.go | 独立 `AIStore`，实现 `ai.Store` 的 run/insight 存取与缓存查找。 |
| audit.go | `audit.Store`：记录、过滤查询、计数、清理。 |
| cdn.go | 自定义 CDN 规则的 CRUD 与深拷贝。 |
| false_positive.go | 误报抑制规则 CRUD 与资产抑制判断。 |
| notify.go | 通知渠道 CRUD、启用列表、项目解绑与通知游标。 |
| pipeline.go | 自定义流水线模板 CRUD 与按名称/序号查找。 |
| policy.go | 项目策略定义 CRUD（存于私有 KV 命名空间）。 |
| schedule.go | cron/一次性调度 CRUD、到期查询与运行记录。 |
| mem_test.go | 事件保留期与 SQLite 行为对齐测试。 |

## 对外契约（Use this package）

- `New() *Store`：创建空存储，所有 map 初始化；无参数、无 I/O、无后台 goroutine。
- `NewAIStore() *AIStore`：创建独立的 AI 存储；与 `Store` 不共享锁或数据。
- 核心接口：`*Store` 的方法集满足 `asset.Store`、`asset.ProjectStore`、`asset.QueryStore`、`model.Store`、`model.BatchStore`、`model.ChangeStore`、`model.OutputStore`、`model.CursorStore`、`model.PipelineStore`、`model.PolicyStore`、`model.FalsePositiveStore`、`model.ScheduleStore`、`model.NotifyStore`、`user.Store`、`user.MCPTokenStore`（含可选的 `user.MCPTokenPolicyStore`）与 `audit.Store`。编译期断言只出现在 `audit.go`、`false_positive.go`、`notify.go`、`pipeline.go`、`policy.go`、`schedule.go` 与 `ai.go`，其余接口靠方法形状满足。
- `EnqueueJob`/`EnqueueJobs`：按 `(StageID, DedupKey)` 去重；空 `DedupKey` 视为不去重（区别于 SQLite 的 `UNIQUE(stage_id, dedup_key)` 会约束空字符串）。返回 `created bool`/新建数量。
- `LeaseJob`：在写锁下选择同一 capability、状态 `queued` 且所属扫描为 `pending`/`running` 的最早作业；设置 `leased`、`Attempt++`、租约与心跳，无作业返回 `model.ErrNotFound`。
- `Heartbeat`/`MarkJobRunning`/`CompleteJob`/`FailJob`：校验 `LeaseOwner` 与状态，租约不匹配返回 `model.ErrLeaseLost`；`FailJob(retry=true)` 在剩余尝试次数内回到 `queued`。
- `RequeueExpired`、`CancelJobsByScan`、`RequeueFailedByScan`、`CountJobStatusByScan`、`ListQueuedCapabilities`：与 SQLite 版本相同的状态机语义，但没有 `BEGIN IMMEDIATE`，依靠 Store 的互斥锁串行化。
- `UpsertAsset`/`UpsertEdge`：attrs 右覆盖、tags 保序并集、非空 source 覆盖、`first_seen` 保留、`last_seen` 刷新；资产唯一键为 `(projectID, type, value)`。
- `RecordObservation`：按 `(ScanID, StageID, SubjectType, SubjectValue, State)` 合并 attrs 并刷新时间；`UpsertEndpoint` 按 `(ProjectID, Method, URL)` 合并，保留非空字段。
- 读取方法普遍返回克隆值（`cloneAsset`、`cloneScan`、`cloneJob` 等），调用方修改返回值不会影响内部状态；但嵌套的 `Progress` 等字段是否为深拷贝取决于各 clone 辅助，跨 goroutine 复用返回值时不要假设完全隔离。

## 状态与生命周期

`Store` 只有内存 map 与一个 `sync.RWMutex`，进程退出即丢失；没有文件、连接、迁移或后台任务。所有写方法在 `Lock` 下执行，读方法在 `RLock` 下执行。`DeleteProject`/`DeleteScan` 手工遍历并删除子对象，模拟 SQLite 的 `ON DELETE CASCADE`；`store` 中的 cron/策略等私有 KV（如 `\x00xlens.scan_policies`、`\x00xlens.false_positives`）也随项目删除被隐藏或清理。

## 不变量

1. 所有方法必须在调用方选择的 `context` 下立即返回；本包不响应取消，也不会阻塞等待 I/O。
2. 返回的指针是副本；但调用方仍不应长期持有并假定其代表最新状态。
3. 作业去重与租约依赖 Store 级互斥锁；一个进程内只能有一个 `Store` 实例持有同一份数据，不能跨进程共享。
4. `DeleteProject` 之后，所有按项目过滤的查询都不得再返回该项目数据；手工级联必须与新表保持同步。
5. `RegisterUser` 在锁内计数 `system_admin`，保证并发首个注册只有一个成为 `system_admin`。

## 与 SQLite 实现的差异

- **缺失能力**：`FingerprintRepo` 的全部方法（`ListFingerprintRules`、`CreateFingerprintRule`、`UpdateFingerprintRule`、`DeleteFingerprintRules`）、`DashboardRepo` 的全部聚合方法（`DashboardAssetCounts` 等）、`EventRepo` 的 `RecentEvents`/`LatestEvents`、`AIRepo` 的 run/insight 方法在 `*Store` 上不存在；AI 需显式使用 `NewAIStore()`。
- **无 SQL 约束**：唯一性、外键、`CHECK`、索引均由 Go 逻辑模拟；某些非法引用可能被接受或返回不同的错误。
- **排序与分页**：各方法手工 `sort.Slice` 后 `paginate`，与 SQLite 的 `ORDER BY` 在相同字段上可能稳定；未显式排序的列表（如部分 map 遍历）不保证顺序一致。
- **时间**：租约与部分状态使用 `time.Now()` 本地时钟；SQLite 仓储统一 `UTC().Format(RFC3339Nano)`，跨时区测试需注意。
- **状态持久性**：没有 WAL、`busy_timeout`、迁移或关闭流程；无法测试磁盘损坏、`SQLITE_BUSY`、级联外键失败等生产故障。

## 依赖

- 出：`internal/core/asset`、`internal/core/audit`、`internal/core/cdn`、`internal/core/user`、`internal/scanner/model`、`internal/ai`。
- 入：`internal/auth`、`internal/service`、`internal/scanner/*`、`internal/api`、`internal/mcp`、`internal/core/asset`、`internal/ai` 的测试通过它构造仓储；当前没有非测试消费者。
- 红线：与 `internal/storage` 相同，不得被 `internal/api`/`internal/mcp` 直接 import。

## 失败模式与日志

本包不写日志。失败通过返回 `model.ErrNotFound`、`model.ErrConflict`、`model.ErrLeaseLost`、`user.ErrNotFound`、`user.ErrConflict`、`user.ErrMCPTokenNotFound` 表达；写入不会因磁盘或锁超时失败。排查时关注调用方对哨兵错误的判断，以及是否误把 `*Store` 当作跨进程存储。

## 测试

- `mem_test.go`：事件保留期与 SQLite 对齐（旧事件删除、空扫描键消失、重复清理幂等）。
- 其余实现主要由上层包测试间接覆盖；建议补充：`LeaseJob`/`RequeueExpired` 的边界、`DeleteProject` 级联完整性、缺失接口的显式编译断言。

## 已知限制与技术债

- 注释仍写 “mirrors the PostgreSQL semantics”，但仓库已统一为 SQLite；属于注释漂移。
- 缺少指纹、仪表盘与 AI 方法的统一实现，导致同一 `*Store` 不能注入所有服务接口。
- 空 `DedupKey` 的去重语义与 SQLite 唯一索引不一致，测试中构造空键会得到不同结果。
- 无持久化、无迁移、无真实约束，不适合作为集成测试之外的运行存储。

## 延伸阅读

- [internal/storage](../README.md)：SQLite 生产实现与表结构。
- [internal/auth](../../auth/README.md)：账号测试如何使用本包。
- [docs/module-map.md](../../../docs/module-map.md)：分层与红线。
