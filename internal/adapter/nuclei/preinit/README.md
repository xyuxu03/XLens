# internal/adapter/nuclei/preinit — nuclei 配置目录预置

> 分层与依赖红线见 [docs/module-map.md](../../../../docs/module-map.md)；仓库总览见 [README.md](../../../../README.md)。
> 本包必须保持“只做进程环境准备”的定位：不得引入业务依赖，也不得被除 nuclei 适配器以外的包导入。

## Summary

本包是一个只有 `init()` 的辅助包，被 `internal/adapter/nuclei` 以空白导入方式触发。它在 nuclei 库完成初始化之前把 `NUCLEI_CONFIG_DIR` 指向一个可写目录，避免 nuclei 把配置写进用户 home 或只读路径。它没有导出符号、没有能力契约，也不参与 planner→scheduler→worker→exec→reduce→merger 主链路；唯一作用是在进程启动时产生一次文件系统副作用。对外契约可概括为“导入即生效”。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| preinit.go | `init()`：解析 `XLENS_NUCLEI_CONFIG_DIR`（否则 `./data/cache/nuclei`），写入 `NUCLEI_CONFIG_DIR` 并 `MkdirAll` |

## 对外契约（Use this package）

- 无导出函数或类型；效果完全来自包级 `init()`，因此必须使用空白导入：

  ```go
  _ "github.com/xyuxu/xlens/internal/adapter/nuclei/preinit"
  ```

- 目录选择：优先环境变量 `XLENS_NUCLEI_CONFIG_DIR`；为空时使用相对于**当前工作目录**的 `./data/cache/nuclei`。随后无条件覆盖 `NUCLEI_CONFIG_DIR`，并以 `0o755` 递归创建目录。
- 所有设置错误被显式忽略（`_ =`），预置失败不会阻止进程启动；随后的 nuclei 调用若因目录不可写而失败，会以引擎错误形式暴露。

## 状态与生命周期

唯一状态是进程级环境变量 `NUCLEI_CONFIG_DIR` 与磁盘上的配置目录。`init()` 在包加载时执行一次，早于 `nuclei.New`/`NewThreadSafeNucleiEngineCtx` 等调用；没有 goroutine、定时器或清理逻辑。目录内容由 nuclei 自行管理（例如 `reporting-config.yaml`），本包不读写其中的文件。

## 不变量

1. `init()` 必须保持轻量且不返回错误，不得 panic，否则整个进程无法启动。
2. 只允许通过空白导入触发；若其他包依赖本包的符号会破坏导入顺序假设。
3. 不得在此处读取应用配置或解析数据目录布局，它拿不到 `internal/dirs` 的 `Layout`。

## 依赖

- 出：仅标准库 `os`、`path/filepath`。
- 入：`internal/adapter/nuclei`（空白导入）。当前只有这一处。
- 红线：不得 import 任何 `internal/*` 业务包、`internal/api`、`internal/mcp`、`internal/service`；当前无违例。

## 失败模式与日志

本包没有任何日志。`os.Setenv` 与 `os.MkdirAll` 的错误被丢弃，因此目录不可写、环境变量非法等情况在本层不可见；症状会延后表现为 nuclei 加载模板或写配置失败。排查时应直接检查进程的 `NUCLEI_CONFIG_DIR` 与目录权限。

## 测试

- 无直接测试。建议补：设置 `XLENS_NUCLEI_CONFIG_DIR` 后断言 `NUCLEI_CONFIG_DIR` 与目录存在；以及未设置时的回退路径。由于副作用发生在 `init()`，测试需在子进程或可重置的辅助函数中做。

## 已知限制与技术债

- 默认路径 `./data/cache/nuclei` 相对当前工作目录，而应用的真实数据目录由 `internal/dirs` 解析，两者可能不同；`cmd/xlens` 目前也没有设置 `XLENS_NUCLEI_CONFIG_DIR`。建议由入口显式传入解析后的目录。
- 错误被静默丢弃，没有最低限度的诊断日志。

## 延伸阅读

- [internal/adapter/nuclei](../README.md)
- [internal/dirs](../../../dirs/README.md)
- [docs/module-map.md](../../../../docs/module-map.md)
