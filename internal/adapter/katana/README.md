# internal/adapter/katana — Web 爬虫

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；仓库总览见 [README.md](../../../README.md)。
> 本包是 ProjectDiscovery 边界：`types.Options`、`output.Result` 不得越过本包；不得 import `internal/api`、`internal/mcp`、`internal/service`。

## Summary

本包实现 `capability.WebCrawler`，用 katana 的 standard（`net/http`）引擎爬取单个根 URL，输出 URL 方法、来源标签、状态码、技术栈和表单结构（`capability.CrawlResult`）。它支持已知文件（robots.txt/sitemap.xml）、表单提取、JS 响应抓取、可选的 jsluice 与实验性表单提交；认证头（含 Cookie）与出站代理都会透传。它不负责页面去重入库、范围授权和限速判定（范围与限速在主链路 executor/rate 层，另有本包的输出侧兜底）。对外入口是 `New` 与 `Crawl`，在 `cmd/xlens` 中注册为 `crawl` 执行器（在 vuln 策略的 DAST 分支中是可选阶段）。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| adapter.go | `New`/`Crawl`、`knownFilesMode`、`crawlScope`/`crawlZone`/`crawlURLAllowed` 与 `discardWriter` |
| adapter_test.go | 范围判定、known-files、锚点发现、响应数上限、表单透传 |

## 对外契约（Use this package）

- `New(cfg Config, log *slog.Logger) *Adapter`：`Config` 含 `DefaultDepth`、`Concurrency`（默认 10）、`RateLimit`（默认 150）、`Timeout`、`KnownFiles`（默认 `all`）、`FormExtraction`、`ScrapeJSResponses`、`JSLuice`、`AutomaticFormFill`、`MaxPages`（默认 2000）、`MaxResults`（默认常量 `maxCrawlResults` = 200）、`MaxBodyBytes`（默认 8MiB）。
- `Adapter.Crawl(ctx, q capability.CrawlQuery, emit func(capability.CrawlResult) error) error`：每个查询只爬 `q.Root` 一个根。深度优先取 `q.Depth`，其次 `cfg.DefaultDepth`，最后 3；`q.RateLimit` 其次 `cfg.RateLimit`；`q.MaxResults`/`MaxPages`/`MaxBodyBytes` 非零覆盖配置。`q.Headers` 经 `capability.HeaderPairs` 变成 `CustomHeaders`，因此 Cookie 与会话头可到达受保护页面；`q.Proxy` 交给 katana（支持 http/socks5）；`q.OutOfScope` 透传；`q.Timeout` 映射为 `CrawlDuration`。
- known-files 模式由 `knownFilesMode(job, cfg)` 决定：job 值优先，`off/none` 关闭，`robots/robotstxt` 与 `sitemap/sitemapxml` 只开对应项，其余为 `all`。
- 结果过滤：`crawlURLAllowed` 丢弃含 `*{}` 的模板/通配 URL，只允许根的可注册域及其子域（含显式端口）；IP 根按字面匹配，不会误放行相邻 IP。
- emit 由互斥锁串行化；达到 `maxResults` 时置 `limitReached` 并取消爬取，正常返回已有 emit 错误而不是失败。`ctx` 取消返回 `ctx.Err()`；引擎 panic 被 recover 并记为 `katana panic`。

## 状态与生命周期

本包无跨调用状态；`Adapter` 只持有配置与 logger。每次 `Crawl` 创建 `types.Options`、crawler 和可取消子上下文，结束时关闭 crawler 与选项；`discardWriter` 取代默认 writer，避免 katana 把结果打到 stdout。

## 不变量

1. 只使用 standard 引擎：本包不引入浏览器，也没有“headless 不可用则回退”的分支；任何新增 headless 支持都必须保持无浏览器时的可运行路径。
2. 输出必须经过 `crawlURLAllowed`，否则跨站链接或通配模板会污染端点集合。
3. `maxResults` 上限必须生效并以正常返回结束，不能因预算耗尽把 job 标记为失败。
4. 认证头必须以请求头形式透传，Cookie 不得被丢弃或改写。

## 依赖

- 出：`internal/capability`；外部为 katana 的 `types`/`standard`/`output`、`goflags`、`gologger`、`golang.org/x/net/publicsuffix`。
- 入：`cmd/xlens`（注册 `crawl`）。
- 红线：不得 import `internal/api`、`internal/mcp`、`internal/service`；当前无违例。

## 失败模式与日志

`types.NewCrawlerOptions` 或 `standard.New` 失败返回包装错误；爬取错误包装为 `katana crawl`。跳过 URL 记 Debug 键 `katana skip URL`，请求错误经 `discardWriter.WriteErr` 记 `katana request error`（endpoint/source/err）。被 `crawlURLAllowed` 过滤的 URL 不产生任何日志。

## 测试

- `adapter_test.go`：`TestCrawlURLAllowed`、`TestKnownFilesMode` 为纯单测；`TestCrawlFollowsAnchorsWithLargeInlineScript`、`TestCrawlStopsAtResponseLimit`、`TestCrawlCarriesForms` 使用 httptest 本地服务，不依赖外网或外部二进制。

## 已知限制与技术债

- 模块地图把本包描述为“可选 headless”，但源码明确删除了 Chrome 候选并只保留 standard 引擎；文档与实现不一致，应以源码为准。
- `cmd/xlens` 只从配置接线 `DefaultDepth/Concurrency/RateLimit/Timeout/KnownFiles/FormExtraction/ScrapeJSResponses`，未传 `JSLuice`、`AutomaticFormFill`、`MaxPages`、`MaxResults`、`MaxBodyBytes`；因此 `adapters.katana.jsluice` 等配置实际不生效。
- 配置默认 `adapters.katana.max_results` 为 2000，但未接线；适配器实际默认是 `maxCrawlResults` = 200，与配置默认和测试断言均指向 200 的现状矛盾。建议统一为单一来源。
- `Config.Timeout` 在 `Crawl` 中未被读取，爬取时长完全来自 `CrawlQuery.Timeout`。

## 延伸阅读

- [internal/adapter/apiextract](../apiextract/README.md)
- [internal/scanner/exec](../../scanner/exec/README.md)
- [docs/module-map.md](../../../docs/module-map.md)
