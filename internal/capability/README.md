# internal/capability — ProjectDiscovery 无关的能力契约

> 分层与依赖红线见 [docs/module-map.md](../../docs/module-map.md)；仓库总览见 [README.md](../../README.md)。
> 强制红线：本包不得 import `github.com/projectdiscovery`（`.golangci.yml` 的 `capability-no-projectdiscovery`）。
> 现状更进一步：本包不 import 任何 `internal/...` 包，只依赖标准库。

## Summary

`capability` 是执行引擎与适配器之间的**纯数据契约层**：每个能力由一组 `Query`/`Result` 结构和
一个带 `emit` 回调的接口组成。`internal/adapter/*` 实现这些接口（内部可用 PD），
`internal/scanner/exec` 负责把 job 输入解码成 Query、把 Result 转成 reducer 输入。

本包负责：子域枚举、DNS 解析、子域变异生成、端口扫描、HTTP 探测、服务指纹、TLS 采集、ASN 查询、
Web 爬取、漏洞扫描、API/端点提取、路径 fuzz、CIDR 运算、截图，以及认证头渲染 `HeaderPairs`
和一组测试替身 `Fake*`。它**不负责**任何 I/O、重试、限速、持久化或权限判断——这些都归适配器和 scanner 各层。

链路位置：`planner` 用 `CIDRTool` 估算规模；`exec` 为每个能力构造 `Executor`；`reduce`
对 Result 做类型断言并转成 `asset.Finding`；`internal/adapter` 实现接口。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| `scan.go` | 端口/HTTP/服务指纹/TLS/ASN/爬取/漏洞扫描的 Query、Result 与接口。 |
| `subdomain.go` | `SubdomainQuery`、`Subdomain`、`SubdomainEnumerator`。 |
| `resolve.go` | `ResolveQuery`、`ResolveResult`、`DomainResolver`（含 `IsWildcard`）。 |
| `generate.go` | `GeneratorQuery`、`SubdomainGenerator`。 |
| `extract.go` | `ExtractQuery`/`ExtractRecord`/`ExtractParam`/`ExtractCandidate`/`SecretResult`/`DomainResult`、`APIExtractor`。 |
| `sensitive.go` | `SensitiveQuery`/`SensitiveBody`/`SensitiveScanResult` 等检测契约与 `SensitiveEngine`/`SensitiveEngineProvider`/`SensitiveFetcher(Factory)`。 |
| `fuzz.go` | `FuzzQuery`、`FuzzResult`、`WebFuzzer`。 |
| `brute.go` | `BruteTarget`/`BruteQuery`/`BruteResult`、`CredentialBruter`（含 `Configured` 字典门）。 |
| `cidr.go` | `CIDRTool`：展开/合并/区间/差集/切分/计数。 |
| `headers.go` | `HeaderPairs`：把认证头 map 渲染为稳定排序的 `Key: Value` 列表。 |
| `fake.go` | 8 个测试替身：Subdomain/Resolver/Generator/Port/HTTP/ServiceFP/TLS/Fuzzer。 |
| `sensitive/` | **子包**：敏感检测核心（纯 Go、零外联的纯检测实现）。`Engine`/`NewEngine`/`Limits`（窗口几何与 token 上限见子包 README）、内置+自定义规则（`RuleSpec`/YAML）、关键词预筛、PDF 文本提取，以及 `AsCapabilityEngine` 把不可变快照适配成本包的 `SensitiveEngine` 契约。按 arch 分层它属于 capability 域：service/api 直接消费；页面抓取等网络 I/O 边界仍在 adapter 与 exec 侧，子包自身的全部 I/O 只有进程内正则/ automaton/PDF 解析。 |

## 对外契约（Use this package）

### 布局说明（根包 vs 子包）

根包继续保持"纯契约、只依赖标准库"；`sensitive/` 是本目录目前唯一的子包，
属于 capability 域的**纯检测实现**，依赖根包契约 + `internal/extract`（内置规则
单一来源）+ `internal/core/asset`，不 import 父包以外的任何 `internal/` 上层，
因此与根包无环。分层测试（`internal/arch`）据此允许 service 层直接引用。

### 能力名与接口对应

流水线能力名（定义在 `internal/scanner/pipeline/contract.go`）与接口的对应关系：

| 能力名 | 接口 | Query → Result |
|---|---|---|
| `subdomain` | `SubdomainEnumerator` | `SubdomainQuery` → `Subdomain` |
| `resolve` | `DomainResolver` | `ResolveQuery` → `ResolveResult`（另有 `IsWildcard`） |
| `generate` | `SubdomainGenerator` | `GeneratorQuery` → `string` |
| `port_scan` | `PortScanner` | `PortScanQuery` → `PortResult` |
| `http_probe` | `HTTPProber` | `ProbeQuery` → `ProbeResult` |
| `service_fingerprint` | `ServiceFingerprinter` | `FingerprintQuery` → `FingerprintResult` |
| `tls_inspect` | `TLSInspector` | `TLSQuery` → `TLSResult` |
| `asn_resolve` | `ASNResolver` | IP/ASN → `ASNRecord` |
| `crawl` | `WebCrawler` | `CrawlQuery` → `CrawlResult` |
| `vuln_scan` | `VulnerabilityScanner` | `VulnScanQuery` → `VulnResult` |
| `sensitive_scan` | `SensitiveEngine`（经 `SensitiveEngineProvider` 每作业取快照；实现见子包 `sensitive/`） | `SensitiveBody` → `SensitiveScanResult` |
| `api_extract` | `APIExtractor` | `ExtractQuery` → 三个回调 |
| `fuzz` | `WebFuzzer` | `FuzzQuery` → `FuzzResult` |
| `brute` | `CredentialBruter` | `BruteQuery` → `BruteResult`（弱口令命中；`Configured` 反映字典非空） |

`Screenshotter` 不是流水线能力，只被 `internal/service.ScreenshotService` 使用（本机 Chrome，无运行时下载）。

### 统一调用约定（所有带 emit 的接口）

签名形如 `Xxx(ctx context.Context, q XxxQuery, emit func(XxxResult) error) error`：

- `emit` 可被调用 0..N 次；返回 nil 表示本能力成功（零结果不是错误）。
- `emit` 返回 error 时，实现必须立即停止并返回该 error；`exec` 用它传播下游写库失败。
- 实现必须尊重 `ctx` 取消：在循环/发送前检查 `ctx.Err()` 并返回。
- 契约**不承诺** `emit` 并发安全。现有适配器在调用 `emit` 前自行加锁（如 `httpx`/`naabu` 的 `emitMu`），
  自定义实现若并发发送需自行串行化或由调用方保证。
- 错误语义：能力级失败返回 error；单个目标失败通常被实现吞掉并继续（例如一个域名解析失败不影响其他域名），
  具体由适配器决定。本包不定义哨兵错误。

### 关键字段语义（零值即默认）

- `PortScanQuery.Proxy`：仅 connect 模式支持 socks5；SYN 模式与 http 代理不支持（见字段注释）。
- `FingerprintQuery.Proxy`：引擎没有 dialer hook，非空值只作为告警，连接仍直连。
- `ProbeQuery`/`CrawlQuery`/`VulnScanQuery`/`FuzzQuery` 的 `Headers`：项目/扫描认证材料（含 `Cookie`），
  会覆盖能力级默认头；nil 表示不附加。
- `ProbeResult.FinalURL`：跟随重定向后的最终 URL；它与 `URL` 不同时，响应字段描述的是**最后一跳**。
- `ProbeResult.TLS` 是内嵌的 `*TLSResult`；`ResponseHeaders` 只含精选子集（Server、Set-Cookie、
  WWW-Authenticate、Location、X-Powered-By、X-Frame-Options、CSP、HSTS）。
- `CrawlQuery.KnownFiles` 取值 `""`/`"robots"`/`"sitemap"`/`"all"`；`JSLuice`、`AutomaticFormFill`
  属于深度/有副作用开关，调用方必须用策略预算把关。
- `FingerprintResult.Protocol` 是小写协议名（ssh/mysql/redis…）；HTTP 家族走 `http_probe`，下游会丢弃。
- `VulnResult` 除基础命中信息外还携带 `Description`/`Reference`/`CVEID`/`CWEID`/`CVSSScore`/`TemplateURL`/
  `MatcherName`/`Request`/`Response` 等漏洞详情字段（请求/响应已截断）。

### 提取能力：`APIExtractor.Extract`

`Extract` 有三个回调：`endpoints func(ExtractCandidate) error`、`secrets func(SecretResult) error`、
`domains func(DomainResult) error`。`ExtractQuery` 的门控字段 `OpenAPI`/`GraphQL`/`JS`/`Forms`/`Response`
镜像策略；`Secrets` 额外开启 secret 挖掘。`Origins` 是待探测 spec 的 webapp origin，`Sites` 是可直接抓取的
live 根（使 JS/API 提取不依赖爬虫），`Records` 是爬取观察。

`ExtractCandidate` 的 JSON 契约：`method`、`url`、`params,omitempty`、`content_type,omitempty`、
`status_code,omitempty`、`source`（openapi|graphql|katana|js|form|response）、`confidence`
（authoritative|candidate|weak）、`from,omitempty`。`ExtractParam` 为 `name`/`in,omitempty`/
`type,omitempty`，`in` 取值 query|path|body|header|response。`SecretResult` 为 `kind`/`value`/`from`/
`context`；`DomainResult` 为 `host`/`from`。这些词表必须与 [internal/extract](../extract/README.md) 保持一致，
否则 reducer 与 storage 的置信度阶梯会失配。

### 测试替身：`Fake*`

`FakeSubdomainEnumerator`、`FakeResolver`（带 `Wildcard`）、`FakeGenerator`（尊重 `Limit`）、
`FakePortScanner`、`FakeHTTPProber`、`FakeServiceFingerprinter`、`FakeTLSInspector`、`FakeFuzzer`。
它们按固定顺序回放 `Results`，先返回 `Err`（若非 nil），每次发送前检查 `ctx`。仅用于测试，不要在生产装配中使用。

## 状态与生命周期

本包无状态：没有全局变量、缓存、goroutine 或定时器。所有结构都是每次调用新建的值对象；
`Fake*` 的字段是测试数据，不应跨测试复用可变状态。

## 不变量

1. **PD-free**：不得 import `github.com/projectdiscovery`；PD 类型只能在 adapter 内部出现，跨边界前转换。
2. **无内部依赖**：本包不得 import `internal/adapter`、`internal/storage`、`internal/scanner` 等任何内部包，
   避免契约层反向依赖实现。
3. **纯数据**：Query/Result 只含字段，不含方法行为、不做校验、不做 I/O；默认值语义由适配器解释。
4. **emit 错误即中止**：实现必须把 `emit` 的 error 原样返回，不能吞掉；否则扫描会静默丢结果。
5. **reducer 依赖精确类型**：`reduce.Register` 用类型断言（如 `a.(capability.PortResult)`），
   改字段类型/重命名 Result 会直接 panic 或在编译期断裂。
6. **词表一致**：`ExtractCandidate.Source/Confidence` 的取值必须与 `internal/extract` 常量、storage 的
   `endpoint.confidence` 阶梯一致。
7. **JSON tag 是协议**：带 tag 的提取类型（`ExtractCandidate` 等）会被 REST/MCP/storage 消费，改动需全链路同步；
   其余结构是本进程内的 DTO，不承诺 JSON 形状。

## 依赖

- 出：仅标准库（`context`、`sort`、`strings`、`time`）。
- 入：`internal/adapter/*`（全部能力适配器）、`internal/scanner/{exec,reduce,planner}`、
  `internal/service/{scan,screenshot,service}.go`、`cmd/xlens/main.go`，以及大量测试。
- 红线：`.golangci.yml` 的 `capability-no-projectdiscovery`；另保持“不 import internal 包”的现状。

## 失败模式与日志

本包不写日志。典型失败与归属：

- 构造/连接失败或目标非法 → 适配器返回 error，`exec` 标记 job 失败。
- `emit` 写库失败 → 适配器返回该 error，job 失败并可由 scheduler 重试。
- 单目标探测失败、代理不支持（如 `FingerprintQuery.Proxy` 非空）→ 适配器告警/跳过，能力整体仍成功。
- 排查线索在适配器日志与 scan event；本包只提供字段（如 `PortResult.IsCDN`、`ProbeResult.CDNName`）供上层归因。

## 测试

- 本包无直接单元测试；`Fake*` 被 `internal/scanner/exec`、`scheduler`、`adapter/*` 的测试大量使用，
  可作为契约的间接回归。
- 建议补：一个编译期断言文件，确保所有 adapter 类型满足对应接口（`var _ capability.X = (*Adapter)(nil)`），
  以及 `HeaderPairs` 的排序/空值用例。

## 已知限制与技术债

- 部分字段注释描述了引擎限制（SYN/HTTP 代理、指纹代理直连），契约无法在类型层阻止误用。
- `VulnResult` 的注释使用中文，其他结构用英文，风格不统一。
- `CIDRTool` 与 `mapcidr` 适配器之间没有编译期 `var _` 断言，接口漂移只能靠调用点暴露。
- `Screenshotter` 与流水线能力混在同一包，读者容易误以为它是可编排 stage。

## 延伸阅读

- [internal/extract 提取器注册表](../extract/README.md)
- [internal/core/asset 资产模型](../core/asset/README.md)
- [internal/scanner/exec 能力接线](../scanner/exec/README.md)
- [模块地图](../../docs/module-map.md)
