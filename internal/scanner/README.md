# internal/scanner — 扫描执行引擎（层总览）

> 分层与依赖红线见 [docs/module-map.md](../../docs/module-map.md)；仓库总览见 [README.md](../../README.md)。
> 本目录不是 Go 包，而是执行引擎的分层索引。引擎只消费 service 传来的计划与策略，不得反向 import `internal/service`、`internal/api`、`internal/mcp` 或 `internal/storage` 的具体实现。

## Summary

`internal/scanner` 是 XLens 的执行引擎：planner 把目标、策略与模板物化成计划，scheduler 按 recipe 顺序驱动阶段并把输入切成任务，queue 负责幂等入队与租约，worker 池租约执行，exec 把 `model.Executor` 适配到具体能力 runner 与 Reducer，merger 是所有发现的唯一入库路径。辅助子包 cancel、rate、count 分别提供按扫描取消、分层限速与阶段发现计数。它**不负责**传输层协议、业务编排、持久化 SQL 或 ProjectDiscovery 类型的适配——这些分别属于 api/mcp、service、storage 与 adapter。

## 文件清单

| 子包 | 职责一句 |
|---|---|
| [planner](planner/README.md) | 目标 + 策略 + 模板 → `Scan`/`Stage` 计划（固定 recipe 阶段列表），扩展估算与两阶段确认；纯计算、无 IO |
| [scheduler](scheduler/README.md) | 控制面状态机：依赖扇入、分批物化、feedback 回灌、暂停/恢复/取消/重试/追加阶段；从不执行 job |
| [queue](queue/README.md) | 基于 `model.JobStore` 的任务队列：确定性 dedup key、批量入队、租约与过期回收 |
| [worker](worker/README.md) | 每能力 worker 池：租约、心跳、执行、完成/失败，取消传播到 job context |
| [exec](exec/README.md) | 能力执行适配：解码 `Job.Inputs`、通过 `Runner` 调用引擎、接线 Reducer、落阶段输出 |
| [reduce](reduce/README.md) | 每能力 Reducer 注册表：能力结果 → 资产 finding；纯函数、PD-free |
| [merger](merger/README.md) | 所有发现的唯一入库路径：规范化 → 范围/出网检查 → upsert 资产 → 追加观察 |
| [cancel](cancel/README.md) | 按 scan 索引的在途 job 取消注册表 |
| [rate](rate/README.md) | 全局/扫描/组/主机四级令牌桶限速（QPS 与 PPS） |
| [count](count/README.md) | 进程内阶段发现计数器，worker 与 scheduler 之间共享 |
| [model](model/README.md) | 全链路共享数据模型、状态机枚举与 `Store` 接口 |
| [target](target/README.md) | 目标解析/分类/规范化/去重（纯逻辑） |
| [policy](policy/README.md) | 四维策略、预设与解析顺序 |
| [pipeline](pipeline/README.md) | 能力注册表、转换器注册表与内置模板（Contract/Converter） |

## 对外契约（Use this package）

装配顺序由 `cmd/xlens` 完成：`planner.New(cidrTool)` → `service.ScanService` 调用 `Planner.Plan` → 计划落库 → `scheduler.New(store, queue.New(store), cfg, log)` → `worker.New(queue, executors, emitFactory, cfg, log)` → 两者 `Run(ctx)`。

- **计划**：`planner.Planner.Plan(Request) (*Plan, error)` 返回可持久化的 scan/stage/target；`RequiresConfirmation` 为真时只返回 `Estimate`，需带 `Confirm=true` 重试。
- **控制面**：`scheduler.Scheduler` 的 `Run(ctx)` 是主循环，`WakeScan(ctx, scanID)` 唤醒评估；生命周期入口为 `Pause`、`Resume`、`Cancel`、`Retry`。它可以返回 `model.ErrInvalidState`（`AppendStage` 已随可变 DAG 删除）。
- **队列**：`queue.Queue.Enqueue(ctx, JobSpec)` 以 `hash(stage_id, canonical(records))` 作为 dedup key 幂等入队；`Lease`/`Heartbeat`/`Complete`/`Fail` 是 worker 使用的租约 API；`RunReaper` 周期回收过期租约。
- **执行**：`worker.Pool.Run(ctx)` 为每个能力起槽位；`exec.Executor.Execute(ctx, job, emit)` 解码输入、调用 `Runner`、把结果交给 reducer 并通过 `emit` 进入 merger。
- **取消/限速/计数**：`cancel.Registry.Add/CancelScan`、`rate.Controller`、`count.StageFindings.Inc/Get` 分别由 worker、exec 与 scheduler 共享。

## 状态与生命周期

运行期状态分布在各子包：scheduler 持有评估循环与扫描生命周期；queue 持有默认租约 TTL（60s）、最大尝试次数（3）与回收间隔（20s）；worker 持有每能力槽位与心跳 goroutine；exec 持有待刷新的阶段输出缓冲；rate 持有分层 bucket；count 持有 `sync.Map` 计数。持久状态全部在 `model.Store` 的实现（`internal/storage`，PostgreSQL）中。进程退出时由传入的 `context.Context` 取消各 `Run` 循环；本层不自行关闭存储。

## 不变量

1. 主链路单向：planner → scheduler → queue → worker → exec → reduce → merger。任何入口（REST/MCP/CLI）都必须经 service 走到这条链，不允许旁路执行能力。
2. 只有 merger 能写资产与观察；exec/reduce 只产生 `asset.Finding`，通过 `EmitFunc` 交给 job 级 merger。
3. scheduler 是控制面，不得直接执行 job；worker 是执行面，不得修改阶段状态以外的控制状态；exec 不得访问 store 的控制面方法。
4. planner 保持纯计算（无 IO、无存储、无网络）；CIDR 数学只能通过 `capability.CIDRTool` 注入。
5. recipe 是唯一执行方式：严格按 `Stage.Ordinal` 顺序一次推进一个阶段，不提前启动兄弟阶段、不重开任何阶段。DAG/反馈执行路径与用户自定义 pipeline 已删除（`model.ExecutionDAG` 仅作历史行读兼容）。
6. 阶段输入类型必须由 pipeline 的显式转换器连接；scheduler 物化时按 `Stage.Inputs` 读取上游 `StageOutput`，游标以 `seq > lastSeq` 增量推进。
7. `model` 与 `policy`、`pipeline`、`target` 保持 PD-free；`rate` 是 scanner 层唯一直接 import ProjectDiscovery（`ratelimit`）的子包，不得扩散到其他子包。

## 依赖

- 出：`internal/capability`（能力契约与 `CIDRTool` 等接口）、`internal/core/asset`、`internal/core/cdn`、`internal/netx`（exec 的出站代理）；各子包之间按主链路单向依赖。`internal/storage/storagetest` 仅出现在测试中。
- 入：`internal/service` 是唯一编排缝，构造 planner/scheduler/worker 并调用生命周期；`cmd/xlens` 是最终装配点；`internal/api`/`internal/mcp` 只能经 service 间接使用本层。
- 红线：scanner 子包不得 import `internal/api`、`internal/mcp`、`internal/service`、`internal/storage`（实现包）；生产代码不得 import `internal/adapter`，具体适配器在 `cmd/xlens` 注入到 `model.Executor`。

## 失败模式与日志

- 计划失败：目标为空、未知管道/执行模式、策略引用未知能力、CIDR 计数/分片失败；由 service 转为 4xx。
- 状态冲突：暂停/恢复请求与当前状态不符返回 `model.ErrInvalidState`（HTTP 409）。
- 租约丢失：worker 心跳/完成时返回 `model.ErrLeaseLost`，job 会被重新入队或标记 dead。
- 执行失败：`FailJob` 在尝试次数未耗尽时重排队，否则 `failed`；扫描最终由 scheduler 标记 `failed` 或 `completed`。
- 日志使用 `log/slog`，集中在 scheduler/queue/worker/merger；事件写入 `ScanEvent`（如 `scan_started`、`stage_done`、`asset_discovered`），排查优先看事件流与 job 的 `error` 字段。

## 测试

- 各子包均有独立 `*_test.go`，多数使用 `internal/capability/capabilitytest` 假能力与 fake executor，不依赖真实网络。
- `cmd/xlens/e2e_pg_test.go` 覆盖 PostgreSQL 下的端到端链路；`scheduler` 的 recipe/materialize 测试覆盖控制面细节。
- 缺失：跨 planner→worker→merger 的统一集成测试较分散，建议补一条“计划→执行→观察落库”的最小闭环。

## 已知限制与技术债

- `rate` 直接依赖 PD 的 `ratelimit`，与“适配器之外不碰 PD”的总体倾向不完全一致；若未来要求 scanner 完全 PD-free，需要替换为内部令牌桶。
- 执行模式默认值不统一：planner 对空模式默认 `dag`，而 service 对非 vuln 策略显式选择 `recipe`；直接调用 planner 的代码需自行传入正确模式。
- 本目录没有 Go 源文件，因此没有包级 `go doc` 或包级测试；所有契约以子包 README 为准。

## 延伸阅读

- [internal/scanner/model](model/README.md)
- [internal/scanner/planner](planner/README.md)
- [internal/scanner/pipeline](pipeline/README.md)
- [docs/module-map.md](../../docs/module-map.md)
