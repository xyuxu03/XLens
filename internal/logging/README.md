# internal/logging — 按大小滚动的日志 writer 与 slog 双写装配

> 分层与依赖红线见 [docs/module-map.md](../../docs/module-map.md)；仓库总览见 [README.md](../../README.md)。
> 只依赖标准库（ADR 0007），不得引入日志框架或反向依赖 internal 包。

## Summary

本包提供 `Rotator`（按文件大小滚动的 `io.Writer`，保留固定数量的历史分段）与 `DualWriter`（把同一份日志同时写控制台与滚动文件）。它不选择日志级别/格式/handler（在 `cmd/xlens` 的 `setupLog` 中完成），也没有后台 goroutine、定时器或全局状态；不参与扫描主链路。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| logging.go | `Rotator` 的打开/写入/滚动/清理，以及 `DualWriter` 组合 |
| logging_test.go | 验证滚动与分段清理、双写行为 |

## 对外契约（Use this package）

| 入口 | 行为与语义 |
|---|---|
| `NewRotator(dir, name string) (*Rotator, error)` | 创建 `<dir>/<name>`，目录 0750；默认 `MaxBytes=10 MiB`、`Keep=7`；失败返回 `os` 错误 |
| `(*Rotator).Write(p []byte) (int, error)` | 并发安全（`sync.Mutex`）。`size+len(p) > MaxBytes` 时先滚动；滚动失败返回真实错误并告警 stderr，关闭句柄不复用，后续写入可重开恢复 |
| `(*Rotator).Close() error` | 幂等关闭；已关闭返回 `nil` |
| `(*Rotator).Path() string` | 当前活动日志文件路径 |
| `DualWriter(console io.Writer, file *Rotator) io.Writer` | 返回 `io.MultiWriter`；调用方负责关闭 rotator |

`MaxBytes`/`Keep` 是导出字段，可在首次写入前调整；滚动后旧文件重命名为 `<name>-<unix-nanos>`。

## 状态与生命周期

`Rotator` 持有目录、文件名、当前 `*os.File`、已写字节数与互斥锁。`NewRotator` 打开文件并读取现有大小，`Close` 释放句柄，进程退出前必须关闭（`cmd/xlens` 的 `closeFn` 负责）；无 goroutine。

## 不变量

1. 分段必须保持 `<name>-<unix-nanos>` 命名：`prune` 用前缀 `r.name+"-"` 识别并按文件名字典序删除，改命名会导致旧分段永不清理。
2. `Write` 必须在持锁状态下维护 `size`，否则滚动阈值漂移、可能产生超大文件。
3. 滚动失败不得假成功：返回错误，恢复可写句柄或置 nil 让下次重开；不得继续向已关闭文件写入。
4. `DualWriter` 不拥有 `Rotator`，不得隐式 `Close`。

## 依赖

- 出：仅标准库；入：`cmd/xlens`（`setupLog` 使用 `NewRotator` 与 `io.MultiWriter`）。红线：保持零 internal 依赖。

## 失败模式与日志

目录/文件打不开 → `NewRotator` 返回错误，`cmd/xlens` 提示“日志文件不可用，仅输出到控制台”并降级 stderr。滚动/清理失败 → 返回错误并向 stderr 明确告警；本包自身不写 slog。

## 测试

- `logging_test.go`：`TestRotatorRotatesAndPrunes`（设小 `MaxBytes`、`Keep=2` 验证滚动与保留数）、`TestDualWriter`；本地临时目录，无网络。

## 已知限制与技术债

- 按字节滚动，不按时间切分，不压缩历史分段；单条超大日志会独占一个分段。
- 注释写 “keeping at most KeepFiles”，实际字段名为 `Keep`（注释与字段名不一致，疑似改名残留）。
- `DualWriter` 当前无调用点（`cmd/xlens` 直接用 `io.MultiWriter`），保留为公共便利函数。
## 延伸阅读

- [cmd/xlens/README.md](../../cmd/xlens/README.md)：`setupLog` 的 slog 装配；[internal/dirs/README.md](../dirs/README.md)：日志目录 `Layout.Logs` 的来源。
- [docs/module-map.md](../../docs/module-map.md)：基础设施分层。
