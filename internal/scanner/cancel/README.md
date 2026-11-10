# internal/scanner/cancel — 按扫描索引的在途作业取消注册表

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；仓库总览见 [README.md](../../../README.md)。
> 本包是纯内存、进程内状态，绝不持久化；它的存在只为在 pause_graceful/cancel 时中断正在执行的作业。

## Summary

cancel 维护 `(scanID, jobID) → context.CancelFunc` 的进程内映射，供 scheduler 与 worker 共享。worker 在启动作业上下文后登记 cancel，scheduler 在暂停（graceful）或取消时调用 `CancelScan` 一次性触发该扫描全部在途作业的中断。被中断作业由 worker 以 `retry=true` 失败重排。注册表带 tombstone：一旦某扫描的 `CancelScan` 已触发，此后才登记的作业会立即自中断，避免“租约→登记”窗口与取消波次竞争导致作业永不终止。它明确不持久化、不排队、不执行作业。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| registry.go | `Registry`、`New`、`Add`、`CancelScan`、`Active` 与 tombstone 逻辑 |

## 对外契约（Use this package）

- `New() *Registry`：构造空注册表，内部三张 map 分别为按键、按扫描、tombstone。
- `(*Registry).Add(scanID, jobID string, cancel context.CancelFunc) func()`：登记取消函数并返回注销函数。若同一键已有旧值，旧 cancel 会立即被调用（被取代的登记不能变成永不中断）；若该扫描已 tombstoned，新 cancel 也立即调用。注销函数删除键与索引；删除某扫描最后一项时清除 tombstone，允许后续 `Resume` 重新租约。
- `(*Registry).CancelScan(scanID string) int`：置 tombstone，取出并调用该扫描全部 cancel，返回触发数量。nil 接收者返回 0。
- `(*Registry).Active() int`：当前登记项数量，供测试/指标使用；nil 接收者返回 0。

## 状态与生命周期

`Registry` 由 `cmd/xlens` 的 `cancel.New()` 创建一次，注入 scheduler（`WithCancels`）与 worker（`WithCancels`）。所有 map 受 `sync.Mutex` 保护；cancel 函数在锁外调用，避免在持有锁时执行可能阻塞的取消逻辑。随进程退出而消失，没有 Close/持久化。

## 不变量

1. cancel 注册表不持久化：进程重启后在途作业由租约过期回收，而不是靠这张表。
2. 登记必须幂等可注销：worker 必须 defer 调用 `Add` 返回的函数，否则键泄漏、`Active` 失真。
3. tombstone 只能由“该扫描最后一项注销”清除；提前清除会让取消后新登记的作业逃过中断。
4. 同一 `(scanID, jobID)` 的并发登记由“旧值立即取消”收敛；实现假定 `jobID` 在扫描内唯一。
5. 本包不主动创建 goroutine，也不阻塞调用方。

## 依赖

- 出：仅标准库 `context`/`sync`。
- 入：`internal/scanner/scheduler`（`Pause`/`Cancel` 触发）、`internal/scanner/worker`（作业登记）、`cmd/xlens`（装配）。
- 红线：无内部包依赖，不涉及 ProjectDiscovery 或存储。

## 失败模式与日志

本包不返回错误、不记日志。异常表现是“取消后作业仍运行”或“暂停卡住”：前者通常是 worker 未 defer 注销或未注入同一注册表；后者通常是 tombstone 未生效（不同 Registry 实例）。

## 测试

- `registry_test.go`：取消已触发后的晚登记自取消、最后一项注销后清除 tombstone、并发 Add/Cancel。纯内存，无网络。

## 已知限制与技术债

- tombstone 是永久直到“最后一项注销”；若调用方登记后在作业中途崩溃且没有注销，tombstone 会长期存在（进程重建后自然消失）。
- `CancelScan` 不区分暂停与取消，语义由调用方决定；误用在 drain 暂停上会让作业被中断重排而非自然收敛。

## 延伸阅读

- [../scheduler/README.md](../scheduler/README.md)、[../worker/README.md](../worker/README.md)、[../model/README.md](../model/README.md)
- [../../../docs/module-map.md](../../../docs/module-map.md)
