# internal/scanner/count — 进程内共享阶段发现计数

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；仓库总览见 [README.md](../../../README.md)。
> 计数是进程内易失状态；持久权威值在 `Stage.Findings`，本包只用来弥补“发现已入库但阶段进度尚未回写”的窗口。

## Summary

count 提供一个并发安全的按阶段发现计数器。worker 的 emit 路径（`service.NewEmitFactory` 返回的 `model.EmitFunc`）在 merger 成功入库后调用 `Inc(stageID)`；scheduler 在每个求值趟次用 `Get(stageID)` 与已持久化的 `Stage.Findings` 取较大值，再经 `UpdateStageProgress` 落库。这样进度展示不会等到下一次完整刷新才更新，同时重启后仍以持久值为准。它明确不持久化、不做去重、不统计失败或作业数，也不持有 goroutine。对外只有 `StageFindings`、`NewStageFindings`、`Inc`、`Get`。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| count.go | `StageFindings`（`sync.Map` + `atomic.Int64`）与 `Inc`/`Get` |

## 对外契约（Use this package）

- `NewStageFindings() *StageFindings`：构造空计数器，阶段键在首次 `Inc` 时惰性创建。
- `(*StageFindings).Inc(stageID string)`：阶段计数加一；nil 接收者或空 `stageID` 直接忽略，调用方无需判空。
- `(*StageFindings).Get(stageID string) int`：返回当前计数；未出现过的阶段或 nil 接收者返回 0。方法可在任意 goroutine 并发调用。

## 状态与生命周期

`cmd/xlens` 在装配时创建一个实例，同时注入 `scheduler.WithFindings` 与 `service.NewEmitFactory`，保证写端与读端是同一对象。内部是 `sync.Map[stageID]*atomic.Int64`；没有关闭、重置或清理接口，键随阶段数增长，随进程退出消失。

## 不变量

1. 同一扫描的 scheduler 与 emit 工厂必须共享同一个实例；各建一个会让进度永远读不到新发现。
2. `Get` 只增不减，且只作为“持久值的下界补充”：scheduler 取 `max(Stage.Findings, Get(stageID))`，重启后持久值继续作为权威。
3. 计数只在 merger 返回 `ok=true` 后递增；被范围/出口丢弃的发现不得计数。

## 依赖

- 出：仅标准库 `sync`/`sync/atomic`。
- 入：`internal/scanner/scheduler`（读）、`internal/service`（emit 成功后写）、`cmd/xlens`（装配）。
- 红线：无内部包依赖；不得引入存储或适配器。

## 失败模式与日志

本包不记日志、不返回错误。若进度长期显示 0 但资产已增加，首先检查 scheduler 与 emit 工厂是否共享实例，以及 `WithFindings` 是否被调用。

## 测试

无直接测试。建议补：并发 `Inc` 与 `Get` 的竞态测试、nil 接收者与空 stageID 的边界测试，以及“持久值大于内存值时 scheduler 取较大值”的集成测试（当前由 scheduler 测试间接覆盖）。

## 已知限制与技术债

- 没有 `Reset`/`Delete`：被删除或重跑的阶段会保留计数，scheduler 取 max 的语义下重跑阶段可能短暂沿用旧值，直到持久值追上。
- 计数仅限发现数，不含作业完成数；指标采集需要自行遍历阶段。

## 延伸阅读

- [../scheduler/README.md](../scheduler/README.md)、[../merger/README.md](../merger/README.md)、[../model/README.md](../model/README.md)
- [../../../docs/module-map.md](../../../docs/module-map.md)
