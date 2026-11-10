# internal/scanner/rate — 分层令牌桶限速

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；仓库总览见 [README.md](../../../README.md)。
> 桶按 (level, class, id) 在进程内共享；跨扫描共享是安全边界，不是缓存优化。

## Summary

rate 在 ProjectDiscovery 的 `ratelimit` 库上实现 global → scan → group → host 四层、QPS/PPS 两类的分层令牌桶。exec 在把一批目标交给能力实现之前调用 `Acquire`，对每个输入主机依次消耗各已配置层的令牌。控制器由 `cmd/xlens` 创建一次并注入全部执行器，因此重叠扫描无法突破平台级上限。它明确不负责单次请求内部的 pacing（那属于能力查询参数）、不做队列、不持久化、不决定重试。对外最重要的是 `Controller`、`Config`、`Acquire`、`ClassQPS`/`ClassPPS`。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| rate.go | `Class`/`Rate`/`Config`/`Dimensions`/`Controller`，`New`/`Enabled`/`Acquire`/`ForgetScan`/`Sweep`/`Buckets`/`Close` 与 `take` |

## 对外契约（Use this package）

- `New(cfg Config) *Controller`：必须有配对的 `Close()` 释放底层 limiter goroutine。`Config{Global, PerScan, PerGroup, PerHost map[Class]Rate}`；`Rate{PerSecond float64}` 为 0 表示该层不限速。`ClassQPS`/`ClassPPS` 区分请求速率与包速率。
- `(*Controller).Acquire(ctx, class, Dimensions) error`：按 global → scan → group → host 顺序，对已配置且 id 非空的层各取一个令牌；任一层的 `take` 被 ctx 取消则返回 ctx 错误。`Dimensions{ScanID, Group, Host}` 由调用方提供。
- `(*Controller).Enabled() bool`：任一层任一类别配置了速率即为 true；exec 用它跳过未启用限速时的全部开销。
- `(*Controller).ForgetScan(scanID)`：停止并删除 `id == scanID` 的桶（当前即 scan 层）；`Sweep(ttl) int` 删除空闲超过 ttl 的桶，`ttl<=0` 用 `DefaultIdleTTL=10 * time.Minute`；`Buckets()` 返回存活桶数；`Close()` 取消内部 ctx 并停止全部 limiter。

## 状态与生命周期

`Controller` 持有配置、内部可取消 ctx、互斥锁保护的 `buckets map[string]*entry` 与可替换时钟。桶键为 `level|class|id`，第一次访问时以 `ceil(PerSecond)` 为每秒容量创建，并按 id 记录 `lastUsed`。没有周期 goroutine；`Sweep` 由 `cmd/xlens` 的 `sweepRateBuckets` 每分钟调用一次。`Close` 在运行时关闭时调用。

## 不变量

1. 桶必须跨扫描共享：global 层 key 不含 scan，group/host 层只按域/IP 建键；把 ScanID 混进这些键会复制桶，使并发扫描叠加突破平台上限。
2. 限速层顺序固定为 global → scan → group → host；同一 `Acquire` 要么全部取到，要么因 ctx 取消返回错误（已取到的令牌不退回，属于可接受的轻微损耗）。
3. 所有 limiter 必须被 `Stop()`：`ForgetScan`、`Sweep`、`Close` 都是必要的资源回收路径，否则底层 goroutine 泄漏。
4. `take` 只以 `Limiter.Take` 为事实来源，不用 `CanTake` 快路径（计数与实际发送存在竞争）。

## 依赖

- 出：第三方 `github.com/projectdiscovery/ratelimit`（仅库，不是适配器）；无 `internal/...` 依赖。
- 入：`cmd/xlens`（构造、周期性 `Sweep`、关闭）、`internal/scanner/exec`（`WithRate` + `throttle`）。
- 红线：本包位于 scanner 引擎，允许依赖该第三方限速库；不得引入适配器或存储依赖。

## 失败模式与日志

本包不记日志、不返回业务错误；ctx 取消时返回 `ctx.Err()`，由 exec 的 `throttle` 向上传递，最终表现为作业失败/重排。排查“扫描变慢”时可看 `Buckets()` 与 `Sweep` 返回值，确认桶是否按预期创建/回收。

## 测试

- `rate_test.go`：未配置时不限速、host 层独立桶、host 桶耗尽时阻塞、global 与 class 隔离、`ForgetScan`/`Sweep` 回收。使用真实 limiter 与短超时，不依赖网络。

## 已知限制与技术债

- `ForgetScan` 只删除 `entry.id == scanID` 的桶，即 scan 层；group/host 桶只能等 `Sweep` 空闲回收。包注释“drops buckets belonging to a finished scan”表述过宽。
- `cmd/xlens` 的 `rateConfig` 只填 `Global`/`PerGroup`/`PerHost`，`PerScan` 虽被 `Acquire` 与 `Enabled` 支持，生产装配未使用。
- `take` 为每次阻塞等待启动一个 goroutine；ctx 取消后该 goroutine 会一直存活到令牌可用，属注释承认的“有界泄漏”。

## 延伸阅读

- [../exec/README.md](../exec/README.md)、[../worker/README.md](../worker/README.md)、[../../../docs/module-map.md](../../../docs/module-map.md)
