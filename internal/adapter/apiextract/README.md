# internal/adapter/apiextract — API/端点提取

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；仓库总览见 [README.md](../../../README.md)。
> 本包不是 ProjectDiscovery 适配器：只依赖纯 Go 的 `internal/extract` 与标准 `net/http`；不得 import `internal/api`、`internal/mcp`、`internal/service`。

## Summary

本包把 M6 提取器注册表 `internal/extract` 适配为 `capability.APIExtractor`，实现 `Extract`：从 OpenAPI/GraphQL 文档、爬取记录、页面响应、表单以及 JS/HTML 正文中挖掘端点候选，并在开启时挖掘秘密与子域候选。它会直接抓取每个存活站点的 HTML 与内联/外链脚本，使端点覆盖不依赖爬虫是否调度成功。它不负责爬取、DNS 解析、范围判定和入库。对外最重要的入口是 `New` 与 `Extract`；在 `cmd/xlens` 中注册为 `api_extract`，秘密与域名分别走 `secret_extract`、`domain_extract` 两个 sink。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| adapter.go | `New`/`Extract`/`clientFor`、`headerTransport`、`redirectPolicy`、`mergeExtractRecords`、`toCandidate` |
| auth_test.go | 端到端验证 Cookie 必须随 OpenAPI 文档抓取一起发送 |

## 对外契约（Use this package）

- `New(cfg Config, log *slog.Logger) *Adapter`：`Config` 为 `Timeout` 与 `MaxBodySize`；`Timeout` 零值用 `DefaultTimeout`（10 秒），`MaxBodySize` 当前未被适配器读取。默认客户端 UA 为 `xlens-endpoint-extractor/1.0`，重定向超过 5 跳即停止跟随（`http.ErrUseLastResponse`）。
- `Adapter.Extract(ctx, q capability.ExtractQuery, endpoints func(capability.ExtractCandidate) error, secrets func(capability.SecretResult) error, domains func(capability.DomainResult) error) error`：三个回调都可能为 nil，由调用方保证可用。`q.OpenAPI/GraphQL/JS/Forms/Response` 原样映射为 `extract.Gates`；`q.Secrets` 为真时才跑 `extract.RunSecrets`；`extract.RunDomains` 始终运行并把子域候选交给 feedback 边。
- 抓取配置：无代理且无认证头时复用共享 `http.Client`；否则为本次调用创建客户端——代理经 `netx.Transport(q.Proxy)`（支持 http/https/socks5），认证头由 `headerTransport` 在每个请求上 `Set`，因此 OpenAPI/GraphQL/JS/秘密抓取全部继承认证。`q.Sites` 非空时先调用 `extract.DiscoverSiteRecords` 抓取 HTML 与脚本，再用 `mergeExtractRecords` 与爬取记录按 URL 去重合并（保留已有状态码并追加内联脚本）。
- 返回值：回调返回错误立即中止并透传；正常结束时返回 `ctx.Err()`（未取消即 nil）。

归一化：`toCandidate` 把 `extract.Candidate` 的 Params（`Name/In/Type`）转为 `capability.ExtractParam`，并保留 `Source` 与 `Confidence`（`authoritative|candidate|weak`）。

## 状态与生命周期

`Adapter` 持有配置、共享 `http.Client` 与 logger。共享客户端无请求级认证/代理；带代理或认证的请求使用本次调用创建的临时客户端，随调用结束被 GC，无显式 `Close`（`http.DefaultTransport` 或 `netx` 传输的连接由标准库管理）。本包无 goroutine、定时器或缓存。

## 不变量

1. 认证头必须在 transport 层注入，确保所有提取器的每次抓取都带 Cookie；退回逐请求拼接会重新引入 401 静默空结果。
2. 有代理或认证时不得复用共享客户端，否则请求会绕过守卫代理或泄漏凭据。
3. 去重合并不得丢失爬取记录的 `StatusCode` 与表单元数据。
4. 秘密结果只能通过 `secrets` 回调输出；开关关闭时不得调用 `RunSecrets`。

## 依赖

- 出：`internal/capability`、`internal/extract`（OpenAPI/GraphQL/JS/HTML/秘密/子域提取与站点发现）、`internal/netx`（代理传输）。
- 入：`cmd/xlens`（注册 `api_extract`）、`internal/scanner/scheduler` 的端到端测试。
- 红线：不得 import `internal/api`、`internal/mcp`、`internal/service`；当前无违例。

## 失败模式与日志

代理 URL 非法时 `clientFor` 返回底层错误，`Extract` 直接失败；单个提取器的抓取失败由 `internal/extract` 内部降级，不产生本包错误。本包不写 slog，只有提取器自身可能记录。`exec` 侧会为 `api_extract` 施加阶段预算并把预算耗尽视为部分成功。

## 测试

- `auth_test.go`：使用 httptest 验证无 Cookie 时 OpenAPI 文档不可达、带 Cookie 时能解析出端点；不依赖外网。
- 缺失：代理路径、重定向上限、`mergeExtractRecords` 去重的直接单测。

## 已知限制与技术债

- `Config.MaxBodySize` 未接线：解压缩与读取上限由 `internal/extract` 内部默认值决定，配置字段形同虚设。
- 站点发现数量上限不在这里，而在 `exec.APIExtract` 的 `maxExtractSites`（200）；单独调用本包时没有上限保护。
- 重定向策略返回 `ErrUseLastResponse` 后不再重试，5 跳之外的目标会以最后一次响应呈现，可能与最终页面不一致。

## 延伸阅读

- [internal/extract 源码](../../extract/extract.go)
- [internal/adapter/httpfuzz](../httpfuzz/README.md)
- [docs/module-map.md](../../../docs/module-map.md)
