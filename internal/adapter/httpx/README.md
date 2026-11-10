# internal/adapter/httpx — HTTP 探测与响应画像

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；仓库总览见 [README.md](../../../README.md)。
> 本包是 ProjectDiscovery 边界：`runner.Result` 与 `tlsx` 的 `clients.Response` 不得越过本包；不得 import `internal/api`、`internal/mcp`、`internal/service`。

## Summary

本包把 ProjectDiscovery httpx 的探测结果归一化为 `capability.ProbeResult`，实现 `capability.HTTPProber`（`Probe`）与 `capability.Screenshotter`（`Screenshot`）。它负责状态码、标题、技术栈、CDN、CNAME/A/AAAA、favicon/JARM 哈希、响应头子集以及 TLS 摘要的采集，并把认证头（含 Cookie）透传给探测请求。它不负责 DNS 解析、端口扫描、范围过滤、限速和入库——这些分别由 dnsx/naabu、`internal/scanner/exec`、`internal/scanner/rate`、merger 承担。对外最重要的入口是 `New`、`Probe` 和 `Screenshot`；在 `cmd/xlens` 中注册为 `http_probe` 执行器，截图则注入 `service.NewScreenshotService`。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| adapter.go | `New`/`Probe`/`Screenshot`/`SetMatcher`，以及 `toProbeResult`、`extractKeyHeaders`、`tlsFromClients` 归一化 |
| cdn_test.go | 验证 CDN 开关与自定义 CDN 规则合并不覆盖内置厂商名 |

## 对外契约（Use this package）

- `New(cfg Config, log *slog.Logger) *Adapter`：`Config` 含 `Resolvers`、`Threads`、`Timeout`；零值时 `Threads=25`、`Timeout=15s`，`log` 为 nil 时用 `slog.Default()`。
- `Adapter.Probe(ctx, q capability.ProbeQuery, emit func(capability.ProbeResult) error) error`：`q.Ports` 为空时按 `80,443`；`q.Timeout` 低于 3 秒会被抬到 3 秒；`q.Threads` 直接作为 httpx 线程数（exec 已用执行策略覆盖）；`q.Proxy` 映射到 `Options.Proxy`，`q.Headers` 经 `capability.HeaderPairs` 变成 `CustomHeaders`。emit 由互斥锁串行化，首个 emit 错误后停止继续投递并在收尾返回该错误。`ctx` 取消时调用 `Interrupt()` 等待引擎退出，返回 `ctx.Err()`。
- `Adapter.Screenshot(ctx, q capability.ScreenshotQuery) ([]byte, error)`：使用本机已安装 Chrome（不会运行时下载）；默认超时 20 秒并受 `ctx` deadline 收紧，`Idle` 默认 1 秒；`q.Proxy` 直接传给浏览器，保证重定向与子资源仍走守卫代理；返回空图或超过 20MB 都返回错误。
- `Adapter.SetMatcher(matcher cdn.MatchFunc) *Adapter`：注入用户 CDN 规则，命中后合并 `CDN/CDNName`，但绝不覆盖 httpx 已给出的内置厂商名。

归一化要点：`keyHeaders` 白名单只保留 Server、WWW-Authenticate、Location、X-Powered-By 与安全响应头；`Set-Cookie` 仅记录为 `"present"`，值不入资产图。`TechDetect` 为真时同时打开 `CPEDetect`；`CDNDetect` 为假时 `OutputCDN` 为空，从而真正关闭 httpx 的 CDN 客户端。

## 状态与生命周期

`Adapter` 只持有配置、logger 和启动期注入的 `cdnMatcher`；`silenceOnce` 把 gologger 上限压到 Error。`Probe` 内创建的 runner 与 `Screenshot` 内创建的 browser 都在调用结束时 `Close`，没有常驻 goroutine 或定时器。

## 不变量

1. `emit` 绝不在已记录错误后继续被调用；调用返回的错误必须是首个 emit 错误或 panic/上下文错误。
2. `Set-Cookie` 的值不得写入 `ProbeResult`，否则会话材料会进入资产图（P1 安全约束）。
3. 自定义 CDN 匹配不得覆盖 httpx 内置的厂商名称。
4. 配置了代理时，`Probe` 与 `Screenshot` 都必须真正走代理；截图必须使用 `HTTPProxy` 而非仅 `Options.Proxy`。

## 依赖

- 出：`internal/capability`（输入/输出契约与头转换）、`internal/core/cdn`（`MatchFunc`）；外部为 httpx 的 `runner`、tlsx 的 `clients`、gologger/goflags。
- 入：`cmd/xlens`（注册 `http_probe` 与截图服务）。
- 红线：不得反向 import `internal/api`、`internal/mcp`、`internal/service`；当前无违例。

## 失败模式与日志

`ValidateOptions` 或 `runner.New` 失败会包装为 `validate httpx options` / `create httpx runner` 错误；引擎 goroutine panic 被 recover 并记为 `httpx panic`，同时作为 emit 错误返回。`Screenshot` 找不到 Chrome 时的错误提示安装 chromium/google-chrome。本包不打常规进度日志。

## 测试

- `cdn_test.go`：纯单元测试，覆盖 `cdnOutput` 与 `applyCustomCDN`，不依赖真实网络。
- 缺失：`Probe`/`Screenshot` 的集成测试建议补 httptest 场景（认证头透传、超时、emit 错误短路）。

## 已知限制与技术债

- `Config.Threads` 与 `Config.Resolvers` 在 `New` 中被赋值/默认，但 `Probe` 从未读取，真正生效的是 `ProbeQuery` 字段；属于疑似遗留配置，建议删除或接线。
- `SetMatcher` 在 `cmd/xlens` 中未接线；当前 CDN 自定义规则主要由 `reduce.SetCDNMatcher` 走 reducer 路径，两条路径并存但不冲突。
- `maxRedirects` 与外发头集合为硬编码，没有配置项。

## 延伸阅读

- [internal/adapter/tlsx](../tlsx/README.md)
- [internal/adapter/httpfuzz](../httpfuzz/README.md)
- [docs/module-map.md](../../../docs/module-map.md)
