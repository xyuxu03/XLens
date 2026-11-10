# internal/version — 构建版本戳

> 分层与依赖红线见 [docs/module-map.md](../../docs/module-map.md)；仓库总览见 [README.md](../../README.md)。
> 只存放一个可被链接器覆写的变量，不得引入任何依赖或业务逻辑。

## Summary

本包只承载进程的构建版本字符串：`Version` 默认为 `"dev"`，发布构建由 Makefile 通过
`-ldflags "-X github.com/xyuxu/xlens/internal/version.Version=..."` 注入 `git describe` 的结果。
它不解析或比较版本，不生成构建信息，也不在扫描主链路上；`cmd/xlens` 读取它写入日志、`/health`
响应和 MCP server version。对外只有一个符号 `Version`。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| version.go | 声明包级变量 `Version`，并注释链接时注入方式 |

## 对外契约（Use this package）

| 符号 | 语义 |
|---|---|
| `var Version = "dev"` | 当前二进制版本，直接读字符串；未注入时为 `"dev"` 且不报错 |

运行期只读、无锁；仓库内没有任何运行期赋值路径，写入只发生在链接期。

## 状态与生命周期

本包无状态。`Version` 是进程级变量，随二进制加载而存在，无创建/关闭/清理过程。

## 不变量

1. `Version` 必须留在 `internal/version`：version.go 注释说明链接器按完整 import path 解析
   `-X`，main 包符号的该形式不可用；移回 main 会让版本注入静默失效。
2. 变量名必须与 Makefile 的 `LDFLAGS` 中 `-X github.com/xyuxu/xlens/internal/version.Version=$(VERSION)`
   一致，改名会破坏发布流程。

## 依赖

- 出：无。入：`cmd/xlens`（`version` 子命令、启动日志、`/health`、MCP version）。
- 红线：不应 import 任何仓库内包，保持零依赖。

## 失败模式与日志

不返回错误、不写日志。唯一可观察的失败是版本未注入，表现为输出 `dev`；排查点是 Makefile 的
`LDFLAGS` 是否传给了 `go build`。

## 测试

无直接测试。建议在 CI 用 `-ldflags` 构建后断言 `Version != "dev"`。

## 已知限制与技术债

- version.go 注释提到 go1.27 链接器行为，未在仓库内独立验证，现状按注释执行。
- 仅有版本串，没有 commit/构建时间/Go 版本字段；扩展会牵动 Makefile。

## 延伸阅读

- [cmd/xlens/README.md](../../cmd/xlens/README.md)：版本的消费方；[docs/module-map.md](../../docs/module-map.md)：包分层索引。
- [README.md](../../README.md)：构建与发布说明。
