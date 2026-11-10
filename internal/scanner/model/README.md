# internal/scanner/model — 全链路共享的扫描数据模型

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；仓库总览见 [README.md](../../../README.md)。
> 本包只允许依赖 `internal/core/asset`，不得 import ProjectDiscovery、storage 或任何兄弟 scanner 包。

## Summary

本包定义 Scan、Stage、Job、Observation、Target、Endpoint 等核心数据模型，以及状态机枚举、查询过滤器和持久化接口 `Store`。它是 planner、scheduler、queue、worker、storage 与 service 层共享的唯一事实来源：任何一层对“扫描进展到哪一步”的理解都必须回到这里的类型。本包**不负责**编排、执行、持久化实现或策略解析——这些分别在 scheduler、exec、storage 与 policy 中完成。最常用的入口是 `ScanStatus`/`StageStatus`/`JobStatus` 的 `Terminal`/`Active` 判定、`Store` 组合接口，以及 `Executor`/`EmitFunc` 执行契约。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| model.go | Scan/Stage/Job/Target/Observation/Endpoint/ScanEvent 主模型、枚举与 `Executor`/`EmitFunc` |
| store.go | `Store` 及其 9 个子接口、查询过滤器、`ErrNotFound`/`ErrConflict`/`ErrLeaseLost`/`ErrInvalidState` |
| record.go | 阶段之间流动的强类型记录（`ResolveName`、`PortRecord`、`ProbeRecord`、`TLSRecord`、`DomainRecord` 等） |
| batch.go | 多目标批次 `Batch`/`BatchStatus` 与 `BatchStore` |
| pipeline.go | 用户自定义管道 `Pipeline`、作用域常量与 `PipelineStore` |
| policy.go | 项目级策略定义 `PolicyDefinition` 与 `PolicyStore` |
| schedule.go | 周期扫描 `Schedule` 与 `ScheduleStore` |
| notification.go | 通知渠道 `NotificationChannel`、游标与 `NotifyStore` |
| change.go | 监控差分 `AssetChange`/`ChangeType` 与 `ChangeStore` |
| false_positive.go | 漏洞误报抑制规则 `FalsePositive` 与 `FalsePositiveStore` |
| proxy.go | 平台出站代理池 `Proxy` 与 `ProxyStore` |
| mask.go | `MaskedObservations`：对 secret 观察值脱敏的只读副本 |

## 对外契约（Use this package）

**1. 状态判定：`ScanStatus` / `StageStatus` / `JobStatus`**

- `ScanStatus.Terminal()`：`completed`、`failed`、`cancelled` 为终态；`Active()`：`pending`、`running`、`pausing`、`cancelling` 为仍可推进；`Valid()` 覆盖全部 8 个值。
- `StageStatus.Terminal()`：`done`、`failed`、`cancelled`。注意 `StagePaused` 不存在，阶段暂停由扫描生命周期统一表达。
- `JobStatus.Terminal()`：`done`、`failed`、`cancelled`、`dead`。`leased` 与 `running` 的区分是刻意保留的：租约只表示已认领，`running` 才表示开始执行。
- `TargetType.Expansive()` 仅对 `ip_range`、`cidr`、`asn` 返回 true，与 planner 的两阶段确认直接相关。

**2. 持久化：`Store` 组合接口**

`Store` 由 `ScanStore`、`StageStore`、`JobStore`、`TargetStore`、`ObservationStore`、`EndpointStore`、`EventStore`、`OutputStore`、`CursorStore` 组合而成。`JobStore` 的租约操作（`LeaseJob`、`Heartbeat`、`CompleteJob`、`FailJob`、`RequeueExpired`）要求实现方保证事务性与并发安全；`LeaseJob` 无任务可用时返回 `ErrNotFound`，租约已丢失或易主时返回 `ErrLeaseLost`。`EnqueueJob`/`EnqueueJobs` 以 `(stage_id, dedup_key)` 幂等，返回实际新建数量。`DeleteScan` 只应针对终态扫描调用，级联删除 stage/job/event/observation/output，但项目级资产保留。

`BatchStore`、`ChangeStore`、`NotifyStore`、`PipelineStore`、`PolicyStore`、`ProxyStore`、`ScheduleStore`、`FalsePositiveStore` 是**可选**独立接口，不嵌入 `Store`，以便最小测试存储不实现它们。

**3. 执行契约：`Executor` / `EmitFunc`**

`Executor.Execute(ctx, job, emit)` 按 `Job.InputKind` 解码 `Job.Inputs`，把发现通过 `emit`（`EmitFunc = func(context.Context, asset.Finding) error`）送入合并路径。executor 的 `Capability()` 必须与注册时使用的能力名一致。

**4. 观察与输出**

`Observation` 是追加写入的时间线，`RecordObservation` 按 `(scan_id, stage_id, subject_type, subject_value, state)` 幂等；资产保存最新状态，观察保存历史。`StageOutput.Seq` 每阶段单调递增，`CursorStore.GetStageCursor` 以“上次 seq”为游标，因此序列必须从 1 开始才能配合 `seq > last` 的分页方式。

**5. 查询过滤器**

`ScanQuery` 支持按项目、状态列表、管道/策略名、`BatchID`、`ScheduleID` 过滤并分页；`CountScans` 提供总数。`ObservationQuery` 支持 scan/stage/capability/主体类型/主体值/时间下限。`EndpointQuery` 是端点检索的后端契约：`Host` 匹配 `scheme://host[:port]` 前缀，`Path` 是 URL 路径子串，`StatusCode` 精确匹配，`AuthRequired *bool` 是三态（nil 任意、true 需认证、false 公开或未知），`Param` 匹配参数名。`JobCounts.Active()` 汇总 queued/leased/running。

**6. 关键字段速查**

- `Scan`：`Pipeline` 记录策略或模板名；`ExecutionMode` 决定 DAG/recipe；`Policy` 与 `Spec` 是物化时的 JSON 快照；`Seq` 是面向用户的展示序号，稳定键仍是 `ID`；`Name`/`Targets` 是读取模型装饰字段，不写入 scan 表。
- `Stage`：`Capability` 对应 pipeline 注册表；`Ordinal` 是 recipe 顺序；`Round`/`BudgetUsed` 供反馈循环使用；`OnFailure` 为 `abort`（默认）或 `continue`；`Batch` 是该阶段入队批大小。
- `Job`：`InputKind` 决定 `Inputs` 中记录的类型；`DedupKey` 与租约字段不进入公共 JSON；`MaxAttempts` 控制重试上限。
- `TargetSet`/`Target`：`Origin` 为 `inline|file|asset_query`；`Target.State` 取值 `pending|expanded|done|skipped`；`ExpandedFrom` 记录展开来源。
- `Endpoint`：`Source` 为 `openapi|graphql|katana|js|form|response|manual`，`Confidence` 为 `authoritative|candidate|weak`。
- `ScanEvent`：`Seq` 全局或按扫描递增，`Type` 与 `Payload` 由 scheduler/merger 写入，供回放与通知消费。

**7. 可选存储与领域对象**

`Batch` 表示一次多目标提交产生的独立子扫描分组，`ScanIDs` 在读取时从 scan 表解析而非持久化，保证部分创建也可见。`Schedule` 描述周期任务（`cron`、`once`、`monitor` 三种 `Kind`），记录上次/下次运行与最近错误。`Pipeline` 是用户自定义管道的持久定义，`Scope` 为 `global|project`，`Spec` 原样保存，`SchemaVersion` 在读取时做兼容判断。`FalsePositive` 抑制匹配的漏洞资产但保留观察时间线。`Proxy` 是平台代理池条目。这些对象各自由独立 Store 接口持久化，不与核心 `Store` 混杂。

## 状态与生命周期

本包无运行期状态，只定义状态取值。状态迁移由 scheduler、queue、storage 驱动：

- **Scan**：`pending → running`；`running|pending → pausing → paused`；`paused → running`（`Resume`）；任意非终态 `→ cancelling → cancelled`；`running → completed|failed`。`Pause` 只接受 `running`/`pending`，`Resume` 只接受 `paused`，非法请求返回 `ErrInvalidState`（HTTP 409）。
- **Stage**：`pending → running → done|failed|cancelled`。`Retry` 可把已有活跃 job 的终态阶段重新置为 `running`。
- **Job**：`queued → leased → running → done|failed`；失败且还有重试次数时回到 `queued`，次数耗尽为 `failed`；租约过期由 `RequeueExpired` 重新入队或标记 `dead`；`CancelJobsByScan` 把非终态 job 置为 `cancelled`。
- **Batch**：`pending → running → partial|completed|failed|cancelled`，`partial` 表示部分子扫描失败或取消。

这些迁移是**约定**而非本包强制：model 只提供判定辅助函数，真正的迁移合法性在 scheduler 与各 store 实现中。

阶段内部还有一条独立的输入/输出生命周期：阶段首次可运行前必须由 scheduler 依据 `Inputs` 与上游 `StageOutput` 物化 job；阶段进入终态后，只有 `Retry` 或 feedback 重开才会再次产生 job。观察记录没有状态机，`Observation.State` 是自由字符串（`open|closed|alive|dead|new|gone|present` 由 reducer 约定），因此不能依赖 `Valid()` 之类的校验。`Batch` 的状态由子扫描聚合得出，`partial` 专门表示“部分子扫描失败但批次本身已结束”。

并发方面，`Store` 的租约方法（`LeaseJob`、`Heartbeat`、`CompleteJob`、`FailJob`、`RequeueExpired`）会被多个 worker 与回收器同时调用，实现必须用事务/行锁保证“同一 job 同一时刻只有一个持有者”。本包定义模型但不提供并发控制；把 `Job` 当作可变共享对象在 goroutine 间传递是错误用法，worker 应在租约窗口内独占其副本。`ScanProgress` 是聚合值，写入方应以 store 的事务结果为准，避免并发覆盖。

## 不变量

1. 本包只能 import `internal/core/asset`；引入 storage、policy、pipeline 会造成分层倒置与循环依赖，并破坏 worker 平面“无存储访问”的设计。
2. JSON 标签是持久化列与 API/MCP 载荷的共同契约。重命名 `json` 标签会影响数据库快照、前端与外部客户端，必须同时迁移。
3. `Stage.Ordinal` 是 1-based 的 recipe 顺序，recipe 模式严格按它排序执行；DAG 扫描可为 0。新建阶段必须写入稳定 ordinal，不能依赖 map 或时间戳排序。
4. `Stage.Deps` 不含 `target_set` 伪源，也不含 feedback 边；feedback 边只在阶段重开时消费，绝不允许阻塞首次物化。
5. `Job.Policy` 是物化时写入的策略快照（执行 + 代理 + 能力选项 + 强制边界 + 认证），worker 不得为此回头读 store。
6. `Observation` 追加写入且不可变；`MaskedObservations` 返回副本，永不修改入参。
7. `Target.Seq` 表达稳定顺序；`target.Parse` 从 0 开始编号，而 planner 会重排为 1-based。任何新增的“按 seq 游标增量读取”代码都必须以 planner 产出的 1-based 数据为准。
8. `StageOutput.Seq` 必须每阶段单调递增，否则下游 `ListStageOutputs(sinceSeq)` 会漏读或重读。
9. `Scan.ID` 是稳定主键，`Scan.Seq` 只是展示序号；`GetScanBySeq` 是双寻址入口，二者不可混用。`Batch.Seq`、`Pipeline.Seq`、`Schedule.Seq` 同理。
10. 新增枚举值必须同时更新 `Valid`/`Terminal`/`Active` 与 storage 的字符串映射；漏改会让新状态被当成非法值或非终态，导致扫描永远无法收敛。

## 依赖

- 出：仅 `internal/core/asset`（`asset.Type`、`asset.Finding`、`asset.Asset`）。
- 入：几乎所有层。`internal/storage` 与 `internal/storage/mem` 实现 `Store`；`internal/service`、`internal/api`、`internal/mcp`、`internal/scanner/*`、`cmd/xlens` 消费模型类型。
- 红线：不得反向依赖 `internal/storage`（会破坏内存实现与 SQLite 实现的替换）；不得 import `internal/adapter`。

值得注意的是，`Store` 的注释把实现写成 storage 与 storage/mem，但接口本身不包含任何 SQL 或数据库语义；新增仓储实现时只需满足方法签名，不应把具体方言假设写回本包。模型层也不应加入业务规则（如“只有 running 才能完成”），这类规则属于 scheduler，否则内存实现与 SQLite 实现会被迫复制同一套判断。

## 失败模式与日志

本包不打日志。错误语义集中在四个哨兵：`ErrNotFound`（不存在，可用 `IsNotFound` 判断）、`ErrConflict`（唯一约束冲突）、`ErrLeaseLost`（worker 已不持有租约）、`ErrInvalidState`（生命周期请求与当前状态不符，映射 409）。排查时先看 store 返回的是哪个哨兵，再看 scheduler 事件（`scan_failed`、`stage_failed` 等）。`ErrConflict` 通常出现在幂等入队与端点/资产唯一键冲突被误当作错误时；`ErrLeaseLost` 表示租约已过期或被其他 worker 接管，worker 应停止写入该 job 的结果而不是重试写入。`IsNotFound` 只识别 `ErrNotFound`，不要用它判断其他哨兵。

## 测试

- 本包无直接测试文件。模型的正确性主要经由 `internal/storage/*_test.go`、`internal/scanner/scheduler/*_test.go` 与 `cmd/xlens/e2e_sqlite_test.go` 间接覆盖。
- 建议补充：状态判定表驱动测试（`Terminal`/`Active`/`Valid` 的全部枚举）、`MaskedObservations` 不修改入参的断言、以及 `Store` 接口的编译期形状检查。
- 由于 `Store` 是纯接口，任何接口签名变更都会同时影响 SQLite 与内存实现；建议增加一个只做编译期断言 `var _ model.Store = (*storage.Store)(nil)` 的测试文件来提前暴露不一致。

## 已知限制与技术债

- `store.go` 中 `Store` 的注释写着 “Implementations: storage (PostgreSQL) and storage/mem (tests)”，但仓库实际使用 SQLite（`internal/storage` 描述为 SQLite 仓库，`go.mod` 引入 `modernc.org/sqlite`）。注释与现状不一致，应以 SQLite 为准。
- `JobStore` 注释写 `LeadQueuedCapabilities`，实际方法名是 `ListQueuedCapabilities`。
- `Target.Seq` 在 `target.Parse`（0-based）与 `planner`（1-based 重排）之间语义不统一，容易让新的消费方误判首条记录；建议在模型注释中显式标注“入库前由 planner 归一为 1-based”。
- 多个可选 Store 接口分散在独立文件，`storage.Store` 需要逐个满足；新增接口时要同步 SQLite 与内存两套实现。
- `Observation.State`、`Target.State`、`Stage.OnFailure` 都是字符串常量而非独立类型，拼写错误无法在编译期发现；例如把 `abort` 写成 `abortt` 只会让阶段按默认语义运行。建议后续收窄为具名类型或在校验层统一检查。
- `Scan.Policy`/`Scan.Spec`/`Stage.Policy`/`Job.Policy` 都是 `json.RawMessage`，本包不校验其内容；快照结构由 policy/planner 定义，消费方必须按当前 schema 解码并容忍旧版本字段缺失。
- `Target.State` 的四个常量没有对应的 `Valid()` 方法，读取旧数据时无法快速判定合法性。
- `ScanProgress.Settled()` 只统计 done/failed/cancelled，不包含 dead；当失败 job 被回收为 dead 时，进度总数与 settled 可能对不上，展示层需自行处理。
- `Endpoint.Params` 与 `ScanEvent.Payload` 使用 `map`/切片弱类型，查询只能做子串匹配，无法建立结构化索引；量大时需在 storage 侧另建规范化列。

## 延伸阅读

- [internal/scanner 层总览](../README.md)
- [internal/scanner/policy](../policy/README.md)：策略快照的来源
- [internal/scanner/pipeline](../pipeline/README.md)：Contract/Converter 与 `InputKind`
- [docs/module-map.md](../../../docs/module-map.md)
