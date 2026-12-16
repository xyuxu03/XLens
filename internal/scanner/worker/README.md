# internal/scanner/worker — worker 池与作业执行外壳

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；仓库总览见 [README.md](../../../README.md)。
> 本包只负责租约生命周期与执行外壳；能力调用在 `internal/scanner/exec`，入库在 `merger`，排队与去重在 `queue`。

## Summary

worker 把每类能力的执行器变成可并发的 worker 循环：从 `queue.Queue` 租约作业、把 `leased` 推进到 `running`、按配置周期续租、创建带截止时间的作业上下文、调用 `model.Executor.Execute`，最后完成或失败作业。它负责把暂停/取消信号传播到在途作业：被中断的作业以 `retry=true` 失败，从而重新入队（`pause_graceful` 语义），已产生的部分结果保留。它明确不做资产规范化、不做范围判定、不直接访问 storage。对外最重要的是 `Pool`、`New`、`Config`、`EmitFactory`、`ResizeSlots`。

单个作业的完整生命周期：

1. `loop` 先注册 `WorkSignals.Watch(capability)`，再调 `q.Lease(capability, owner)`；`model.ErrNotFound` 表示队列空，支持 `WorkSignals` 时阻塞在 watch 通道上（`Queue.Enqueue`/`Wake` 直接唤醒，不再按槽位轮询 `Lease`）；不支持时按 `PollInterval`→`MaxPollInterval` 指数退避。其他错误记日志后同样退避。整个 Pool 只保留一个 `FallbackPollInterval`（默认 5s）的兜底刷新协程，覆盖队列外部的状态变化。
2. `runJob` 先 `q.MarkRunning`。失败说明租约已被回收/接管，当前 worker 直接放弃，不写终态。
3. 以 `WithEmitFlushRegistration(ctx, &emitter)` 调用 `EmitFactory(job)` 构造 emit；失败以 `retry=false` 失败作业（配置错误重试无意义）。带缓冲的 emit 工厂（`service.NewEmitFactory`）在工厂 ctx 上注册 flusher；不注册的老式工厂照旧逐条落库。
4. 用 `exec.JobTimeout(job)` 创建带截止时间的 `jobCtx`，登记到共享 `cancel.Registry`，启动心跳。
5. 在 `execJob` 的 recover 边界内执行 `exec.Execute(jobCtx, job, emit)`。
6. **终态前强制 Flush**：`flushEmitter` 用 `context.WithoutCancel(ctx)` + 30s 超时调用注册的 `Flush`——Complete 绝不能发生在发现还停留在内存时，失败/中断路径也先落库再 Fail（部分结果保留语义），且 flush 失败会以 `emit flush: ` 前缀失败作业（绝不伪装 Complete）。终态之后 `Discard` 释放缓冲与定时器，迟到的 executor goroutine 收到错误而不是把发现静默堆积。
7. 成功则 `Complete`；失败且 `jobCtx.Err() != nil` 视为被暂停/取消中断，以 `retry=true` 失败；其他失败同样 `retry=true`，由存储层按剩余尝试次数决定重排或 `failed/dead`。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| worker.go | `EmitFactory`、`EmitFlusher`、`WithEmitFlushRegistration`/`EmitFlushRegistration`（flusher 的 ctx 注册通道）、`JobQueue`、`Config`、`Pool`、`New`、`WithCancels`、`Run`/`ResizeSlots`/`TargetSlots`/`Capabilities`，以及内部 `loop`/`runJob`/`execJob`/`flushEmitter`/`heartbeat`/`sleepOrStop` |
| resize_test.go | 使用 fake queue/executor 覆盖增长、收缩、在途作业、0 槽、并发 Resize 与取消 |
| worker_flush_test.go | 终态顺序（flush→Complete/Fail→Discard 共享事件序列）、flush 失败绝不 Complete、中断仍 flush、panic 后仍 flush、老式无注册工厂兼容 |

`Config` 的默认值都在 `New` 内补齐，调用方只需给必填项：

| 字段 | 含义 | 默认 |
|---|---|---|
| `Owner` | 租约持有者标识，写入 `Job.LeaseOwner` | `"worker"` |
| `Slots` | 能力名 → 初始并发 worker 数 | 缺省按 1；显式 0 合法（可运行时再增长） |
| `PollInterval` | 队列空/租约错误后的初始退避（无 `WorkSignals` 时的兜底轮询） | 200ms |
| `MaxPollInterval` | 无 `WorkSignals` 时指数退避上限 | `PollInterval*5`，最高 1s |
| `FallbackPollInterval` | 支持 `WorkSignals` 时整个 Pool 共享的兜底刷新周期 | 5s |
| `LeaseTTL` | 仅用于推导心跳间隔 | 0（由 queue 的 TTL 决定真实租约） |
| `HeartbeatEvery` | 续租周期 | `LeaseTTL/3`，仍为 0 时 10s |

能力名必须与 `pipeline`/exec 构造器使用的名字一致（`resolve`、`port_scan`、`http_probe` 等）；`map[string]model.Executor` 中不存在的键不会被调度，`Slots` 中的未知键也不会启动 goroutine。

## 对外契约（Use this package）

- `New(q JobQueue, execs map[string]model.Executor, emit EmitFactory, cfg Config, log *slog.Logger) *Pool`：`cfg.Owner` 为空时取 `"worker"`；`PollInterval<=0` 取 200ms，`MaxPollInterval<=0` 取 `PollInterval*5`（封顶 1s），`FallbackPollInterval<=0` 取 5s；`HeartbeatEvery<=0` 时取 `cfg.LeaseTTL/3`，仍为 0 则取 10s。若 `q` 实现 `WorkSignals`（`*queue.Queue` 是），`Run` 额外启动一个共享的兜底刷新协程。`execs` 的键是能力名；缺省能力启动 1 个 worker，显式 `Slots[capability]==0` 表示初始空闲。
- `(*Pool).Run(ctx) error`：阻塞直到 ctx 结束且所有 worker 退出；同一 Pool 重复 Run 返回 `ErrPoolRunning`/`ErrPoolStopped`。ctx 取消后关闭所有 stop 通道，worker 在下次 `Lease` 前或 `sleepOrStop` 中退出；在途作业依赖 `jobCtx` 取消，不等待额外宽限期。
- `(*Pool).ResizeSlots(capability string, n int) error`：线程安全热调槽位；`n` 范围 0..`MaxSlotsPerCapability`，未知能力返回 `ErrUnknownCapability`。增长立即启动新 worker；收缩关闭多余 worker 的 stop 通道，但**不取消在途 job**，worker 在 `runJob` 返回后才退出。
- `(*Pool).TargetSlots(capability string) (int, error)`：读取当前目标槽位（运行前读取 pending/配置值）。
- `(*Pool).WithCancels(r *cancel.Registry) *Pool`：注入与 scheduler 共享的取消注册表。作业上下文创建后以 `Add(scanID, jobID, cancel)` 登记，返回的注销函数延迟执行；取消表带 tombstone，暂停/取消在这些登记之后到达也能自中断。
- `EmitFactory func(job *model.Job) (model.EmitFunc, error)`：每个作业构造一次 emit。返回错误会让作业以 `retry=false` 失败（配置/关联缺失重试无意义）；生产实现是 `service.NewEmitFactory`，它在内部构造 `merger.Merger` 并把成功入库的发现计入 `count.StageFindings`。
- `(*Pool).Capabilities() []string`：返回已注册执行器的能力名，顺序不定（map 遍历）。

## 状态与生命周期

`Pool` 持有 queue、执行器 map、emit 工厂、`Config`、logger、`cancels`、可选的 `WorkSignals`，以及动态槽位状态（`sync.Mutex` + `sync.Cond` + 每 worker stop channel）。`Run` 为每个能力槽位启动 goroutine，并在有 `WorkSignals` 时启动一个共享兜底刷新协程；空闲槽位在 `Watch` 通道上阻塞，不产生数据库查询。每个作业在 `runJob` 内创建 `jobCtx`（`exec.JobTimeout(job)` 大于 0 时用 `WithTimeout`，否则 `WithCancel`）、启动心跳 goroutine（ticker），并在返回时停止心跳、注销取消项、取消上下文。因此运行期 goroutine 数量约为所有能力 `Slots` 之和，加上每个在途作业一个心跳 goroutine。心跳每 `HeartbeatEvery` 调 `queue.Heartbeat`；心跳 goroutine 在作业上下文结束或停止信号到来时退出。持久状态全部落在 `model.JobStore`，本包无自有存储。

暂停/取消如何到达 worker：

- `drain` 暂停不中断在途作业：scheduler 置 `ScanPausing`，worker 正常跑完当前作业；`JobStore` 的租约查询只服务 `pending`/`running` 扫描，因此暂停后排队作业不会被新租约取出。
- `graceful` 暂停与取消会调用 scheduler 持有的 `cancel.Registry.CancelScan`，触发本包登记在 `jobCtx` 上的 cancel；`exec.Execute` 返回错误后，`runJob` 看到 `jobCtx.Err() != nil`，以 `retry=true` 失败并重排，部分已 emit 的发现保留。
- 取消还会 `q.CancelScan` 把排队作业置为取消；晚到入队的作业由 scheduler 的 `finishCancelling` 再清扫一次。

## 不变量

1. 租约归属唯一：`MarkRunning`、`Heartbeat`、`Complete`、`Fail` 都带 `Owner`；`model.ErrLeaseLost` 表示租约已被回收或被其他 worker 接管，此时不得继续写该作业的终态。
2. 执行器 panic 必须只失败当前作业：`execJob` 的 `recover` 会记录 `executor panic` 并转为普通错误；这是防止 PD 库 panic 拖垮进程的边界。
3. 中断即重排：`jobCtx.Err() != nil` 时以 `retry=true` 失败作业；正常执行错误同样 `retry=true`，由 `JobStore.FailJob` 按 `MaxAttempts` 决定重排还是终态失败。
4. 失败/完成使用 `context.Background()`，避免 ctx 已取消时写不进终态，导致作业只能等租约过期。
5. worker 不直接 emit 资产：所有 `model.EmitFunc` 调用都来自 exec，emit 内部才进入 merger。
6. 每个能力槽位独立循环、互不共享可变状态；`ResizeSlots` 只影响同能力内的并发，不改变租约语义。收缩不取消在途作业，增长与 `Run` 通过同一把锁串行化，`Run` 用条件变量等待 active worker 归零（不使用动态 `WaitGroup.Add`）。
7. 终态前必 flush：带缓冲的 emit 通过 `EmitFlushRegistration` 注册到 `runJob` 的一次性变量（两次并发 attempt 互不可见，租约丢失/接管时安全）；`Complete`/`Fail` 之前必须成功落库缓冲窗口，flush 失败即作业失败（`emit flush: ` 前缀），中断路径同样先 flush 再重排，保证部分结果保留且无静默丢失。flush 上下文与取消树脱钩（30s 上界），心跳在 `runJob` 返回前一直在续租。

## 依赖

- 出：`internal/scanner/queue`（租约 API）、`internal/scanner/model`（Job/Executor/ErrNotFound/ErrLeaseLost）、`internal/scanner/cancel`、`internal/scanner/exec`（仅 `JobTimeout`）。
- 入：`internal/service`（构造 `EmitFactory`）、`cmd/xlens`（装配并启动 `Pool.Run`）；调度器测试复用本包跑端到端。
- 红线：depguard 未对本包设专门规则；工程约定是只依赖 queue/model/cancel 与 exec 的 `JobTimeout`，不 import 适配器或 storage。当前非测试源码已满足。

## 失败模式与日志

- 无执行器：`Fail(..., "no executor for capability", false)`，作业直接失败不重试（通常是装配错误）。
- 租约丢失：`MarkRunning` 返回错误时记 `slog.Warn("mark running skipped (lease lost)")` 并放弃该作业；心跳失败记 `lease lost during execution`；完成时 `ErrLeaseLost` 记 `lease lost before complete`。均不覆盖其他 worker 的写入。
- 空队列以 `model.ErrNotFound` 表示：有 `WorkSignals` 时阻塞等待唤醒（单个 Pool 每 `FallbackPollInterval` 只做一次 `QueuedCapabilities` 刷新），无 `WorkSignals` 时按 `PollInterval`→`MaxPollInterval` 指数退避；均不记日志。其他租约错误记 `slog.Warn("lease failed", "capability", ...)`。
- `Run` 不返回业务错误；worker 池 goroutine panic 由 `cmd/xlens` 的外层 recover 兜底记录。
- 排查“作业永远 running”：先看心跳日志是否出现 `lease lost during execution`，再看 `exec.JobTimeout(job)` 是否给出了合理上界；若心跳 goroutine 因租约丢失提前退出但执行器未取消，作业会一直占用该槽位直到自身超时（见已知限制）。
- 排查“阶段一直不结算”：检查作业是否全部进入终态；worker 不负责阶段结算，`queued` 残留通常意味着对应扫描不在 `pending`/`running` 状态，租约查询不会取出它们。
- emit 工厂错误统一以 `emit factory: ` 前缀写入作业错误；执行器 panic 的日志键为 `job`、`capability`、`panic`、`stack`，便于定位是哪个引擎崩溃。
- 作业被中断时错误串带 `interrupted: ` 前缀；普通执行失败保留执行器原始错误，便于在 `Job.Error` 中区分恢复路径。

## 测试

- `worker_test.go`：正常执行并完成、失败重试、执行器 panic 被恢复。使用内存 store 与假执行器，不依赖真实网络或外部二进制。
- `resize_test.go`：fake queue/executor 覆盖增长、收缩等待在途 job、0 槽、重复/并发 Resize、ctx 取消、非法能力/槽位数。
- `worker_idle_test.go`：真实 queue/store 下验证 8 个空闲槽位不会持续轮询 `Lease`、入队立即唤醒，以及无 `WorkSignals` 时指数退避与共享兜底刷新。
- 缺失：暂停/取消中断与 `pause_graceful` 重排没有本包级直测，主要靠 `scheduler` 端到端测试间接覆盖；心跳租约丢失已有 `lease_integrity_test.go` 覆盖。
- 建议再补：`emit` 工厂报错时作业必须 `retry=false`、`MarkRunning` 失败时不得写终态。`ResizeSlots` 的负值/未知能力分支已有 fake 测试。

## 已知限制与技术债

- `Config.LeaseTTL` 在本包内只用于推导默认心跳间隔，真正的租约 TTL 由 `queue.New` 的 `WithLeaseTTL` 决定；两处配置需保持一致。
- `WorkSignals` 的唤醒是进程内的（`queue.Queue` 内部 hub）；跨进程直接写库产生的排队作业由单个共享兜底刷新在 `FallbackPollInterval` 内发现，不依赖每个槽位轮询。
- 没有优雅停机：ctx 取消会取消在途作业上下文；作业依赖 `retry=true` 失败路径重排，或租约到期后的 reaper。
- 心跳使用作业上下文作为请求上下文；作业上下文因超时先结束后，心跳不会再去续租，租约也会在 TTL 后自然过期，由 reaper 重排。
- `Capabilities()` 每次调用都重新遍历 map，且返回顺序不稳定；需要稳定顺序的调用方应自行排序。
- 本包不主动创建执行器，也不校验 `execs` 与 `pipeline` 能力名是否一致；装配错误只会以 `no executor for capability` 的作业失败形式暴露。

## 延伸阅读

- [../queue/README.md](../queue/README.md)、[../exec/README.md](../exec/README.md)、[../scheduler/README.md](../scheduler/README.md)
- [../model/README.md](../model/README.md)、[../../../docs/module-map.md](../../../docs/module-map.md)
