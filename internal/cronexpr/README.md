# internal/cronexpr — 最小 5 段 cron 解析与下次触发时间

> 分层与依赖红线见 [docs/module-map.md](../../docs/module-map.md)；仓库总览见 [README.md](../../README.md)。
> 零外部依赖，不访问时钟，也不睡眠或调度任务。

## Summary

本包实现标准 5 段 cron（分 时 日 月 周）的解析与“下一次触发时间”计算，支持 `*`、列表 `a,b`、区间 `a-b`、步长 `*/n` 与 `a-b/n`，以及 `@hourly`、`@daily`/`@midnight`、`@weekly`、`@monthly`、`@yearly`/`@annually` 简写。它不执行任务、不注册定时器、不处理时区配置；`internal/service` 的 `ScheduleService` 用 `cronexpr.Parse` 校验输入并计算 `next_run_at`。本包不在扫描主链路。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| cronexpr.go | `Schedule`、`Parse`、字段位集解析、`Next`、Vixie DOM/DOW 语义 |
| cronexpr_test.go | 解析错误、推进、简写与 Vixie 语义测试 |

## 对外契约（Use this package）

| 入口 | 行为与语义 |
|---|---|
| `Parse(expr string) (*Schedule, error)` | 去首尾空白；空串报 `empty cron expression`；先展开 `@` 简写；必须恰好 5 段；越界报带字段名的错误（`minute:`、`hour:` 等）。周日 `7` 归一化为 `0` |
| `(*Schedule).Expression() string` | 返回解析时保存的表达式（简写已展开） |
| `(*Schedule).Next(from time.Time) time.Time` | 严格晚于 `from` 的第一个触发时刻，秒/纳秒清零，保留 `from` 时区；5 年内无解返回零值 `time.Time{}` |

`Next` 不把 `from` 自身当候选（先截到分钟再加一分钟）。日语义遵循 Vixie cron：日与周都受限时任一匹配即可；只受限一个时按该字段；都未受限则每天匹配。

## 状态与生命周期

`Parse` 成功后 `Schedule` 不可变（未导出位集与布尔标记），可并发调用 `Next`，无需加锁；无文件、无 goroutine、无缓存、无全局变量。

## 不变量

1. 字段是 `uint64` 位集（`type field`）；`Parse` 的上下界（分 0–59、时 0–23、日 1–31、月 1–12、周 0–7）不得放宽，否则位移越界或语义错误。
2. 周日归一化必须留在 `Parse`（7 位并入 0 位），否则 `time.Weekday()` 的 `Sunday=0` 不匹配。
3. `domRestricted`/`dowRestricted` 由原始字段是否等于 `"*"` 决定；改判定会改变 Vixie “或”语义。
4. `Next` 的 5 年上限与零值约定是 `ScheduleService` 判断“永不触发”的依据，不得改成错误或 panic。

## 依赖

- 出：仅标准库（`fmt`、`strconv`、`strings`、`time`）；入：`internal/service`（`schedule.go`）；红线：保持零 internal 依赖，不直接操作数据库或调度器。

## 失败模式与日志

非法表达式 → `Parse` 返回描述性错误，由 service 转成 4xx；永不触发（如 `0 0 31 2 *`）→ `Next` 返回零值且不报错。时区/DST 由 `time.Date` 在传入 `Location` 上处理；本包不写日志。

## 测试

- `cronexpr_test.go`：`TestParseErrors`、`TestNextBasic`、`TestNextDaily`、`TestNextWeeklyAndMonthBounds`、`TestVixieDaySemantics`、`TestShorthandsAndRanges`；纯计算。

## 已知限制与技术债

- 不支持秒级（6 段）、`L`/`W`/`#`、英文月/星期名与 `TZ=` 前缀。
- `Next` 逐分钟推进，稀疏表达式最坏循环到 5 年上限；简写是硬编码 switch，新增需同时改 `Parse` 与测试。

## 延伸阅读

- [internal/service/README.md](../service/README.md)：调度服务如何保存与触发 cron；[docs/module-map.md](../../docs/module-map.md)：包索引。
- [README.md](../../README.md)：项目总览。
