# internal/adapter/httpfuzz — 进程内目录/文件 fuzz

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；仓库总览见 [README.md](../../../README.md)。
> 本包不依赖外部二进制或 PATH：只使用标准库 `net/http` 与 `internal/netx`；不得 import `internal/api`、`internal/mcp`、`internal/service`。

## Summary

本包是 XLens 自带的进程内目录/内容 fuzzer，实现 `capability.WebFuzzer`，取代原先调用外部 ffuf 二进制的适配器。它对每个存活 Web 根并发请求字典路径与扩展名组合，输出状态码、长度、词数、行数、Content-Type 与跳转目标。它内置软 404 校准：先发两个随机路径，若响应稳定则视为通配/catch-all 并丢弃同签名结果；404 也直接丢弃。它不负责范围授权、限速决策和结果入库（由 `exec.Fuzz` 与 reducer 承担）。对外入口是 `New`、`Configured` 与 `Fuzz`；`Configured` 恒为 true，因为无需外部二进制。源码注释称 fuzz 阶段通过 `adapters.fuzz.enabled` 显式开启，但 `internal/config` 的 `FuzzConfig` 只有 `wordlist` 字段，并不存在该开关；该注释与配置结构不一致。`cmd/xlens` 通过 `dictionary.NewFuzzer` 包装后注册为 `fuzz`，阶段本身在策略模板中是可选阶段。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| adapter.go | `New`/`Configured`/`Fuzz`/`fuzzRoot`/`baseline`/`probe`、代理与 TLS 客户端构建 |
| wordlist.go | 内嵌 `wordlist.txt`（1310 条，源自 ARL file_top_2000 字典）与 `LoadWordlist`/`DefaultWordlist`/`parseWordlist` |
| wordlist.txt | 内嵌字典，`#` 开头为注释，支持单二进制部署 |
| adapter_test.go | 命中路径、跳过 baseline/通配、字典解析 |

## 对外契约（Use this package）

- `New(cfg Config, log *slog.Logger) *Adapter`：`Config` 含 `Wordlist`、`Extensions`、`Threads`（默认 20）、`Timeout`（默认 10 秒）、`MaxRequests`（默认 2000，每根候选上限）。
- `Adapter.Fuzz(ctx, q capability.FuzzQuery, emit func(capability.FuzzResult) error) error`：逐个根处理。字典解析顺序为 `LoadWordlist(q.Wordlist)`（文件路径、内联逗号/空白列表，失败回退内嵌）→ 内嵌默认；扩展名取 `q.Extensions`，其次 `cfg.Extensions`，统一补前导点（`php` 变 `.php`）。并发数取 `q.Rate`（语义是线程数而非 QPS），其次 `cfg.Threads`；`q.Method` 默认 GET，可 POST 但无请求体；`q.Headers` 逐请求设置；`q.Proxy` 经 `netx.Transport`，支持 http/https/socks5。
- 超时：`q.Timeout` 为零或大于 `cfg.Timeout` 时用 `cfg.Timeout`，即查询只能收紧不能放宽。`q.MaxTime` 非零时为每个根包一层 `context.WithTimeout`。
- 结果：`emit` 在互斥锁内串行调用；回调返回错误仅停止该根的 worker 池。单根失败记录 `fuzz root failed` Warn 后继续下一个根，最终返回 `ctx.Err()`（未取消即 nil），因此单根错误不向上传播。
- 客户端：不跟随重定向（`ErrUseLastResponse`），便于把 3xx 的 `Location` 作为发现结果；扫描目标常见自签名证书，因此启用 `InsecureSkipVerify`。响应体最多读取 1MiB。

## 状态与生命周期

本包无跨调用状态；`Adapter` 只持有配置与 logger。每次 `Fuzz` 创建 `http.Client`，每个根创建一组 worker goroutine 并由 `WaitGroup` 等待结束；没有常驻 goroutine、定时器或磁盘写入（字典读取除外）。

## 不变量

1. 不得重新引入外部 ffuf 二进制或 PATH 查找；`Configured()` 必须保持恒真。
2. 通配/catch-all 与 404 结果必须被过滤，否则一次 WAF 响应会伪造数千端点。
3. 候选总数必须被 `MaxRequests` 截断，避免字典 × 扩展名放大成无界请求。
4. 请求必须走 `q.Proxy`（若设置），且 `q.Timeout` 不得突破平台上限。

## 依赖

- 出：`internal/capability`、`internal/netx`；标准库 `crypto/rand`、`crypto/tls`、`net/http`。另被 `internal/api/rules.go` 引用 `DefaultWordlist` 暴露内置字典。
- 入：`cmd/xlens`（注册 `fuzz`）、`internal/api`（字典列举）。
- 红线：本包不得 import `internal/api`、`internal/mcp`、`internal/service`（当前无违例）。反方向存在疑似违例：`internal/api/rules.go` 为列举内置字典直接 import 本包，而 `.golangci.yml` 的 `api-mcp-thin` 规则禁止 `internal/api/**` 依赖 `internal/adapter`（P 级），应改为经 service 暴露字典信息。

## 失败模式与日志

代理构造失败返回 `fuzz proxy` 包装错误；根级错误只记 `fuzz root failed`（root/err），不会让 job 失败；单路径请求或读体失败静默跳过。没有 scan event 或进度日志。

## 测试

- `adapter_test.go`：`TestFuzzFindsPathsAndSkipsBaseline`（命中 `/admin`、`/api`，跳过 404）、`TestFuzzSkipsWildcardResponses`（通配页面零结果）、`TestLoadWordlistInlineAndExtensions`（内联列表、默认字典、扩展加点的逻辑）。全部基于 httptest，无外网依赖。

## 已知限制与技术债

- `Config.Wordlist` 在适配器内从未被读取；实际字典来自 `cmd/xlens` 的 `dictionary.NewFuzzer` 包装或查询字段，配置字段易误导。
- 单根失败被吞掉且 `Fuzz` 正常返回，调用方无法区分“没发现”与“全部请求失败”，排查只能依赖 Warn 日志。
- POST 方法没有请求体支持，参数 fuzz 实际未实现（当前是路径/目录 fuzz）；模块地图中“目录/参数 fuzz”的“参数”部分言过其实。
- 并发参数命名为 `Rate`，语义却是线程数，和限速层的 QPS 概念容易混淆。

## 延伸阅读

- [internal/adapter/apiextract](../apiextract/README.md)
- [internal/netx](../../netx/README.md)
- [docs/module-map.md](../../../docs/module-map.md)
