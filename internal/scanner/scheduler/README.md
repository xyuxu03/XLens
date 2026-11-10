# internal/scanner/scheduler — 扫描控制面状态机

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；仓库总览见 [README.md](../../../README.md)。
> 本包只推进状态、解锁阶段、物化并入队；它从不执行能力，也不直接写资产。

## Summary

scheduler 是 planner→scheduler→queue→worker→exec→reduce→merger 主链路的控制面。它按扫描状态驱动一个状态机：`pending → running → completed/failed`，并为 `pausing → paused`、`cancelling → cancelled` 提供收敛路径。核心工作包括：按依赖扇入解锁阶段、通过游标增量读取 target_set 或上游阶段输出、按 `Batch` 切片并经 `queue.Queue.Enqueue` 入队、检查反馈边以重开阶段、汇总作业计数与发现数并落库。它明确不负责执行能力、不负责租约与心跳、不直接写资产，也不解析目标。对外最重要的是 `Scheduler`、`New` 与生命周期方法 `Pause`/`Resume`/`Cancel`/`Retry`/`AppendStage`。

扫描状态与处理的对应关系如下：

| `model.ScanStatus` | 每次求值做什么 |
|---|---|
| `ScanPending` | `startScan`：置 `running`、写 `scan_started`，随即进入 `driveRunning` |
| `ScanRunning` | `driveRunning`：按 `ExecutionMode` 走 DAG 或 recipe，最后 `settleScan` |
| `ScanPausing` | `drainPausing`：等待 `leased+running` 归零后置 `paused`（排队作业保持排队） |
| `ScanCancelling` | `finishCancelling`：重新清扫晚到排队作业，等待全部非终态归零后置 `cancelled` |
| `ScanPaused` / 终态 | 求值直接返回 nil，不做任何推进 |

`driveRunning` 的 DAG 路径每趟做三件事：物化已满足依赖且仍为 `pending` 的阶段；结算依赖已终态且无活动作业的 `running` 阶段；检查反馈边。三者任一产生变化就再跑一趟，最多 64 趟；没有变化时提前退出并 `settleScan`。recipe 路径（`ExecutionMode == model.ExecutionRecipe`）则按 `Ordinal` 只推进第一个非终态阶段，不重开反馈边，也不提前启动兄弟阶段。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| scheduler.go | `Config`/`Scheduler`/`New`，注入项 `WithClock`/`WithIDs`/`WithCancels`/`WithCapabilities`/`WithFindings`，主循环 `Run`/`WakeScan`/`tick`，以及全部事件常量 |
| evaluate.go | `evaluateScan` 状态分派、`driveRunning`（DAG 多趟收敛）、`checkFeedback`、`settleScan`、`drainPausing`、`finishCancelling`、依赖判定 `depsSettled`/`depsFailed`/`depTolerated`、`reportProgress`/`event` |
| materialize.go | `materializeStage`/`fillStage`/`readSource`/`enqueueBatches`/`refreshStage`，游标键与 `convertRecords` |
| lifecycle.go | `PauseDrain`/`PauseGraceful` 常量与 `Pause`/`Resume`/`Cancel`/`Retry`/`AppendStage` |
| recipe.go | `driveRecipe` 与 `recipeBlocked`：recipe 模式按 `Ordinal` 串行推进阶段 |

## 对外契约（Use this package）

- `New(store model.Store, q *queue.Queue, cfg Config, log *slog.Logger) *Scheduler`：默认 `EvaluateInterval=1s`、`PollInterval=200ms`、`PageSize=1000`；`log` 为 nil 时用 `slog.Default()`。`Config{EvaluateInterval, PollInterval, PageSize}` 中 `PageSize` 只限制单次数据库读取，不限制阶段可消费的记录总量。
- `(*Scheduler).Run(ctx) error`：单 goroutine 控制循环，每个 tick 先 `ListActiveScans` 再逐 scan 求值；返回 `ctx.Err()`。`WakeScan(ctx, scanID)` 只是向内部容量为 1 的唤醒通道投递信号，当前实现**不使用** `scanID`（所有 scan 共用一次求值）。
- `(*Scheduler).Pause(ctx, scanID, mode)` / `Resume` / `Cancel` / `Retry`：都会先持久化状态再 `evaluateScan` 一次。`Pause` 仅允许 `ScanPending`/`ScanRunning`，否则返回包装 `model.ErrInvalidState` 的错误；`mode == PauseGraceful` 时额外 `cancelReg.CancelScan(scanID)` 中断在途作业，其他任何字符串等同 `PauseDrain`（不校验取值）。`Resume` 仅接受 `ScanPaused`。`Cancel` 对终态扫描幂等返回 nil，否则置 `ScanCancelling`、取消注册表中的在途作业并 `q.CancelScan` 取消排队作业。`Retry` 调用 `RequeueFailedByScan` 重置失败/死信作业；没有可重排作业时直接返回 nil，否则把仍有活动作业的终态阶段改回 `StageRunning`。
- `(*Scheduler).AppendStage(ctx, scanID, st *model.Stage)`：拒绝 `ScanCancelling`/`ScanCancelled`；`Capability` 必须存在于 `pipeline.Capability` 注册表；阶段名非空且唯一；`Deps` 必须已存在于本扫描。缺省 ID 生成 `stage_` 前缀，状态强制为 `StagePending`，随后事件 `EvStageAppended` 并求值一次。
- `WithCapabilities(map[string]struct{})`：注入有执行器的能力集合；可选阶段（`Stage.Optional`）的能力不在集合中时直接标记 `StageDone` 并跳过，避免没有 worker 租约的阶段挂死扫描。`WithFindings(*count.StageFindings)`：把 worker 侧共享发现计数折叠进 `Stage.Findings`。

物化与结算的具体规则：

- 物化按 `Stage.Inputs` 的每条边独立维护游标（`materializeCursorKey`：target_set 为 `"target_set"`，上游阶段为 `"stage:<name>"`），只消费游标之后的新记录；每读完一页就推进游标，短页即停止。`Stage.Batch` 小于等于 0 时按 `DefaultBatchSize=100` 切片。
- 每条边的 `Convert` 为空表示原样传递，否则按名称查 `pipeline.ConverterByName`；未知转换器或未知能力会返回带阶段名的错误，扫描停在当前求值而不是静默丢数据。
- DAG 阶段结算条件：非可选依赖全部终态，且 `CountJobsByStage` 的 `Active() == 0`（`queued+leased+running`）。`done=0` 且 `failed>0` 记为 `StageFailed`，否则记为 `StageDone`。recipe 路径还要求当前阶段处于 `running`，否则判定 `invalid recipe phase status`。
- 反馈边只在阶段为 `StageDone`、`Feedback.Enabled`、未超 `MaxRounds` 且未超 `Budget` 时检查；重开时状态回到 `StagePending`、`Round+1`，并写 `stage_feedback`。`BudgetUsed` 在新作业入队时累加。
- 扫描结算：全部阶段终态后，有失败且没有任何完成阶段才置 `ScanFailed`，否则 `ScanCompleted`；`scan_completed` 事件携带 `status`/`findings`/`done`/`failed`/`total` 便于时间线排查。

## 状态与生命周期

`scheduler.go` 持有 `store model.Store`、`q *queue.Queue`、`cfg`、`log`、可注入时钟 `now`/ID 生成器 `newID`、共享 `findings *count.StageFindings`、`cancelReg *cancel.Registry`、可选 `availableCaps`，以及 `atomic.Pointer[chan struct{}]` 形式的唤醒通道。唤醒通道在 `Run` 进入时登记、退出时置 nil，容量 1，重复唤醒会被丢弃。本包本身不创建 goroutine；`Run` 由 `cmd/xlens` 启动。暂停/取消的在途作业中断依赖 worker 注入的同一个 `cancel.Registry`。

## 不变量

1. scheduler 不执行作业：任何运行期副作用只能通过 `model.Store`、`queue.Queue` 和事件日志发生；越过这条线会让控制面与执行面职责混叠。
2. DAG 模式下每轮 `driveRunning` 最多 64 趟，并在无变化时提前退出；阶段只有在非可选依赖全部终态后才解锁。可选依赖或 `on_failure=continue` 的依赖失败不会取消下游。
3. 游标只在对应批次成功入队后推进（`SetStageCursor` 在 `Enqueue` 之后）；提前推进会在失败重试时永久丢失记录。
4. 反馈重开只消费游标之后的新记录，且“原始记录转换为零条输入”的批次只推进游标、不消耗 `MaxRounds`/`Budget`。
5. `EvAssetDiscovered` 常量定义在本包，但由 `service.NewEmitFactory` 在 merge 成功后追加，scheduler 自己不会写它。
6. 取消收敛会重新 `q.CancelScan` 一次，清掉取消清扫之后才落入队列的晚到作业；否则扫描会永久卡在 `cancelling`。

## 依赖

- 出：`internal/scanner/model`（Store/Scan/Stage/Job）、`internal/scanner/queue`（`Queue.Enqueue`/`CancelScan`）、`internal/scanner/pipeline`（能力与转换器注册表）、`internal/scanner/cancel`、`internal/scanner/count`。
- 入：`internal/service`（`ScanService` 生命周期与 `WakeScan`）、`cmd/xlens`（装配并启动 `Run`）；测试另外使用 `internal/scanner/{planner,target,worker,exec,merger,policy}`、`internal/storage/mem` 和 `internal/adapter/mapcidr`。
- 红线：`.golangci.yml` 的 depguard 未对本包设专门规则；工程约定是 scheduler 只依赖 model/queue/pipeline/cancel/count，不 import 适配器或 storage。当前非测试源码已满足。

## 失败模式与日志

- 单次 tick 失败只记 `slog.Warn("scheduler tick", ...)`，循环继续；单 scan 求值失败记 `slog.Warn("evaluate scan", "scan", ID, ...)`。
- 状态迁移、阶段进度、入队、事件写入的错误都会向上返回；生命周期方法的调用方（service）负责暴露给 REST/MCP。
- 排查线索：扫描事件类型常量 `EvScan*`/`EvStage*`/`EvJobsEnqueued`/`EvStageFeedback`；`jobs_enqueued` 的 payload 带 `stage` 与 `jobs`；阶段错误串（如 `all jobs failed`、`dependency failed`、`capability not available`）会写入 `Stage.Error`。

事件与写入时机：

| 事件常量 | 写入时机 |
|---|---|
| `EvScanStarted` | `startScan` 把 pending 改为 running 后 |
| `EvScanPaused` / `EvScanResumed` | `drainPausing` 收敛后 / `Resume`（以及 `Retry` 的 reason=retry） |
| `EvScanCompleted` / `EvScanFailed` / `EvScanCancelled` | `settleScan` / `finishCancelling` |
| `EvStageStarted` | `materializeStage` 置 running 后 |
| `EvStageDone` / `EvStageFailed` / `EvStageCancelled` | 阶段结算、依赖失败、能力缺失跳过 |
| `EvStageAppended` / `EvStageFeedback` | `AppendStage` / 反馈重开 |
| `EvJobsEnqueued` | 一次 `fillStage` 产生新作业后 |
| `EvAssetDiscovered` | 不在本包写入，由 `service.NewEmitFactory` 在 merger 成功后追加 |

## 测试

- `scheduler_test.go`：service_scan 端到端（真实 mem store + queue + worker）、pause/resume/cancel。
- `feedback_test.go`/`m9_test.go`：反馈轮次、空批次不烧轮次、`on_failure=continue` 与 abort。
- `recipe_test.go`：recipe 必需阶段失败阻断下游、可选失败继续、不提前启动后续阶段。
- `materialize_test.go`/`cancel_wedge_test.go`/`endpoint_e2e_test.go`：游标翻页、取消晚到作业、API 发现端到端。均不依赖真实网络或外部二进制。

## 已知限制与技术债

- `WakeScan` 的 `scanID` 参数未使用；多扫描并发时一次唤醒会求值所有活动扫描。
- `WithCapabilities` 的注释写“nil 或空集合表示全部能力可用”，但 `capAvailable` 只对 `nil` 返回 true；传入非 nil 的空 map 会让所有可选阶段被跳过。现状与注释不一致。
- `Pause`/`Resume`/`Cancel`/`Retry`/`AppendStage` 在调用方 goroutine 中直接执行 `evaluateScan`，与 `Run` 循环可能并发；`WakeScan` 注释声称求值“永不并发”，两者存在矛盾。建议生命周期方法只投递唤醒信号。
- `AppendStage` 允许“终态扫描”，但随后 `evaluateScan` 对 `completed`/`failed`/`cancelled` 直接 no-op，新阶段不会运行；服务层若需要真正可变 DAG，需要先重开扫描状态。
- DAG 模式固定 64 趟上限，超出后会静默进入 `settleScan`，极深依赖链可能提前收敛。

## 延伸阅读

- [../queue/README.md](../queue/README.md)、[../worker/README.md](../worker/README.md)、[../model/README.md](../model/README.md)
- [../../../docs/module-map.md](../../../docs/module-map.md)
