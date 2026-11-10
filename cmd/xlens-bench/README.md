# cmd/xlens-bench — 面向运行中 REST API 的开发基准命令

> 分层与依赖红线见 [docs/module-map.md](../../docs/module-map.md)；仓库总览见 [README.md](../../README.md)。
> 开发/基准工具，不进入发布产物；`make release` 只构建 `./cmd/xlens`。

## Summary

`xlens-bench` 是仅在开发期使用的基准工具：它通过 HTTP 驱动一个**已经在运行**的 XLens REST
API（不内嵌扫描器、不直接访问数据库），为每个目标创建一个扫描、轮询到终态、汇总资产覆盖与
耗时，输出 Markdown/JSON 报告，并可选地与上一次 JSON 报告做增量对比。它不负责启动服务、
不生成测试目标，也不修改扫描策略实现。入口是 `main` → `parseFlags` → `run`，核心对象是
`bench` 与 `report`。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| main.go | 命令行参数、健康检查、建项目/建扫描、轮询、报告生成与 baseline 对比 |
| main_test.go | 目标文件解析、项目范围推导与扫描名清洗的单元测试 |

## 对外契约（Use this package）

命令形式：`go run ./cmd/xlens-bench [flags]`（Makefile 的 `bench` 目标传
`--targets bench/targets.txt --out bench/report.md`）。

| 参数 | 默认值与语义 |
|---|---|
| `-base-url` | `XLENS_BASE_URL` 或 `http://127.0.0.1:8080`，尾部 `/` 会被去掉 |
| `-token` | `XLENS_TOKEN`；为空表示本地无鉴权模式。非空时发 `Authorization: Bearer` |
| `-targets` | `bench/targets.txt`；每行一个目标，`#` 起注释，空行与重复行跳过 |
| `-name` | 项目/扫描名前缀，默认 `xlens-bench` |
| `-strategy` | `subdomain\|web\|network\|full\|tls`，默认 `web` |
| `-preset` | `stealth\|normal\|aggressive\|custom`，默认 `normal` |
| `-project-id` | 复用已有项目；为空则新建 |
| `-out` | 报告路径，默认 `bench/report.md`；`.md` 会同时写同名 `.json` |
| `-baseline` | 可选的上一次 `report.json`，用于生成 delta 表 |
| `-timeout` / `-poll` | 单目标等待超时（默认 60m）与轮询间隔（默认 10s） |
| `-dry-run` | 只解析并打印目标，不创建扫描 |

错误语义：任何阶段失败都返回 `error`，`main` 打印 `xlens-bench: <err>` 并以退出码 1 结束。
扫描创建失败记为 `create_failed`，轮询失败记为 `poll_failed`，超时先 `POST
/api/v1/scans/<id>/cancel` 再记为 `timeout`；单个目标失败不会中断其余目标。HTTP 非 2xx 会被
转成含状态码与截断正文的错误；响应最多读取 4 MiB。

## 状态与生命周期

进程级状态只有 `options` 与 `bench{opts, client}`；`http.Client` 超时为 60 秒。运行时读取目标
文件，按需创建项目（`POST /api/v1/projects`）与扫描（`POST /api/v1/scans`），轮询
`GET /api/v1/scans/<id>` 与 `/summary`，最后写报告文件（目录 `MkdirAll 0750`，文件 0600）。
无 goroutine、无后台循环，扫描在服务端异步执行。

## 不变量

1. 报告结构（`report` / `targetMetric` 的 JSON 字段）必须保持稳定：`loadReport` 用同一结构
   读取 baseline，字段改名会让 delta 对比失效。
2. 请求路径必须与服务端 REST 契约一致（`/api/v1/health`、`/projects`、`/scans`、`/summary`、
   `/cancel`）；改路由必须同步本工具。
3. 目标文件语义固定：整行 `#` 注释、行尾 `#` 注释、去重且保持首次出现顺序（
   `TestReadTargetsCommentsAndDedup`）。
4. `projectScope` 把域名/子域/URL 归入 `scope_domains`、IP/CIDR/IP 段归入 `scope_cidrs`；
   其它类型（如 ASN）暂按域名处理，改变归类会影响项目范围校验。

## 依赖

- 出：`internal/scanner/model`（`model.Scan`、目标类型、`Status.Terminal()`）、
  `internal/scanner/target`（`target.Parse`）。仅此两个 internal 包。
- 入：无（独立 `package main`）。Makefile 的 `bench` 目标调用。
- 红线：不得被 `cmd/xlens` 或发布构建引用；保持“只通过 REST 驱动”的设计。

## 失败模式与日志

- 健康检查失败 → 立即返回 `health check failed`，不创建项目。
- 目标文件为空 → `no targets in <path>`。
- 创建项目响应缺 `id` / 创建扫描响应缺 `scan.id` → 明确错误或 `create_failed`。
- 轮询失败或被服务端返回非 2xx → 该目标 `poll_failed`，继续下一个。
- 本工具不写 slog，进度与错误打印到 stdout/stderr。

## 测试

- `main_test.go`：`TestReadTargetsCommentsAndDedup`、`TestProjectScope`、`TestSanitizeName`。
  纯函数测试，不访问网络，也不要求运行中的服务器。

## 已知限制与技术债

- `readTargets` 末尾的 `return out, sc.Err()` 在错误分支之后才执行，实际总是 `nil` 错误
  （冗余但无害）。
- 只支持按目标串行扫描，无并发；大规模基准耗时为线性累加。
- 报告只统计 `summary.asset_counts` 的资产类型与总数，不含阶段耗时、失败任务明细。
- `sanitizeName` 截断到 40 字符，极长目标可能产生重名扫描（服务端是否去重取决于其命名策略）。

## 延伸阅读

- [cmd/xlens/README.md](../xlens/README.md)：被驱动的 REST/MCP 进程。
- [internal/scanner/target/README.md](../../internal/scanner/target/README.md)：目标解析语义。
- [docs/module-map.md](../../docs/module-map.md)：入口与工具分层。
