# internal/scanner/queue — 持久 JobStore 之上的队列门面

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；仓库总览见 [README.md](../../../README.md)。
> 本包不持有内存队列，也不实现租约事务；所有状态都在 `model.JobStore`。

## Summary

queue 是 worker 与 scheduler 共同使用的作业队列门面。它在 `model.JobStore` 之上补齐作业构造、确定性去重键、租约默认值、过期租约回收循环与进程内空闲 worker 唤醒。入队时把记录做规范化 JSON 编码（map 键有序、记录排序），以 `sha256(stage_id + NUL + canonical(records))` 生成 `DedupKey`，由存储层保证 `(stage_id, dedup_key)` 幂等。租约本身由 Store 的 `LeaseJob` 原子完成，本包只传递 TTL 与 owner。它明确不执行作业、不做资产入库、不做重试策略决策（只透传 `retry` 标志）。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| queue.go | `Store` 接口、默认常量、`Queue`/`Option`/`New`、`JobSpec`、`Enqueue`/`Lease`/`MarkRunning`/`Heartbeat`/`Complete`/`Fail`/`Reap`/`CancelScan`/`QueuedCapabilities`/`Watch`/`Wake`/`WakeN`/`WakeAll`/`RunReaper`，以及 `canonicalize`/`dedupKey` |
| ids.go | `newUUID`（`github.com/google/uuid`），可通过 `WithIDs` 替换 |

## 对外契约（Use this package）

- `New(store Store, opts ...Option) *Queue`：默认 `DefaultLeaseTTL=60s`、`DefaultMaxAttempts=3`、时钟 `time.Now`、UUID 生成器。选项有 `WithLeaseTTL`、`WithMaxAttempts`、`WithClock`、`WithIDs`。
- `(*Queue).Enqueue(ctx, spec JobSpec) (bool, error)`：`spec` 必须含 `StageID`、`Capability` 与至少一条 `Records`，否则返回错误。`MaxAttempts<=0` 时取队列默认；`Policy` 原样写入作业快照。返回 `created=false` 表示同一阶段同一输入已存在（幂等），不是错误。
- `(*Queue).Lease(ctx, capability, owner) (*model.Job, error)`：透传 `LeaseJob`；无可用作业时返回 `model.ErrNotFound`。`MarkRunning`/`Heartbeat`/`Complete`/`Fail` 都要求 `owner` 匹配，租约过期或被接管时返回 `model.ErrLeaseLost`；`Fail(..., retry=true)` 在剩余尝试次数内重排，否则终态失败。
- `(*Queue).Reap(ctx) (int, error)` 与 `(*Queue).RunReaper(ctx, interval, log)`：前者回收一次过期租约；后者按间隔（`<=0` 取 `DefaultReapInterval=20s`）循环，ctx 结束即返回。回收失败在 ctx 未取消时记 `slog.Warn("reaper requeue expired failed")`，有回收时记 `slog.Info("reaper requeued expired jobs", "count", n)`。
- `(*Queue).CancelScan(ctx, scanID) (int, error)`：取消该扫描全部非终态作业；`QueuedCapabilities` 列出有排队作业的能力。
- `(*Queue).Watch(capability) (<-chan struct{}, func())`：登记空闲 worker 并返回缓冲为 1 的唤醒通道；取消函数必须调用。`Wake` 唤醒该能力的一个 waiter（空能力名 = 每个能力一个），`WakeN` 最多唤醒 n 个，`WakeAll` 广播全部 waiter（仅用于 resume/retry 这类显式转换）。`Enqueue`/`EnqueueBatch`/`Fail`/`Reap` 在可能产生可租约作业时自动唤醒；唤醒只是提示，worker 仍必须 `Lease` 并处理 `ErrNotFound`。

## 状态与生命周期

`Queue` 持有 store、TTL、默认尝试次数、时钟、ID 生成器，以及受互斥锁保护的进程内 waiter 表（无持久状态）。自身无 goroutine、无定时器（`RunReaper` 由调用方启动）。持久状态完全在 `model.JobStore`：作业、租约、去重键、尝试次数。`Watch` 返回的通道与取消函数一一对应，取消后移除 waiter；进程退出时没有需要关闭的资源。

## 不变量

1. 去重键必须只由 `stage_id` 与规范化后的记录内容决定：记录顺序不同、map 键顺序不同都必须得到同一键，否则重复入队会造成重复扫描。
2. 规范化在入队前完成；`Inputs` 保存的是排序后的 JSON 数组，后续执行器按该顺序解码。
3. 租约语义属于 Store：本包不得自行实现内存队列或本地锁，否则多实例/重启语义会分叉。
4. `reaper` 只回收过期租约，不猜测 worker 存活；使用 `context.Background()` 之外的外部取消应通过 ctx 停止循环。
5. 唤醒是提示而非租约：不得因为收到唤醒就跳过 `Lease` 或假设一定存在任务；单个任务最多唤醒一个 waiter 对应槽位，避免大量并发槽位惊群空转。

## 依赖

- 出：`internal/scanner/model`（`Job`/`JobStatus`/`JobStore` 错误）。
- 入：`internal/scanner/scheduler`（物化入队、取消）、`internal/scanner/worker`（租约生命周期）、`cmd/xlens`（构造与启动 reaper）；测试使用 `internal/storage/storagetest`。
- 红线：depguard 未对本包设专门规则；工程约定是只依赖 `model`，不 import 适配器、storage 或上层入口。当前非测试源码已满足。

## 失败模式与日志

- 入队参数缺失返回普通 `fmt.Errorf`；JSON 编码失败返回包装错误。
- 租约相关错误原样透传，worker 用 `model.ErrNotFound` 区分“队列空”与真实错误。
- reaper 日志见上；ctx 已取消时抑制告警，避免停机噪音。

## 测试

- `queue_test.go`：幂等且与记录顺序无关、参数校验、租约/心跳/完成、失败重试到终态、过期租约回收。使用内存 store，不依赖网络。
- `watch_test.go`：按能力隔离的 `Watch`/`Wake`/`WakeN` 有界唤醒与取消后不再接收唤醒。

## 已知限制与技术债

- 包注释写“typed batch enqueue”，`Store` 也声明了 `EnqueueJobs`，但 `Queue` 没有批量入队方法；批量实际由 scheduler 的 `enqueueBatches` 按 `Batch` 切片后逐次 `Enqueue` 完成。

## 延伸阅读

- [../scheduler/README.md](../scheduler/README.md)、[../worker/README.md](../worker/README.md)、[../model/README.md](../model/README.md)
- [../../../docs/module-map.md](../../../docs/module-map.md)
