# internal/scanner/exec — 能力执行器与 reducer 接线

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；仓库总览见 [README.md](../../../README.md)。
> 本包只做“解码输入 → 叠加策略 → 出口/范围守卫 → 限速 → 调能力 → 写阶段输出/emit 发现”的接线；资产入库在 merger，能力实现在 adapter。

## Summary

exec 把 `capability` 包定义的 PD 无关接口包装成 `model.Executor`。每个能力构造器（`Resolve`/`Subdomain`/`Port`/`HTTP`/`Fingerprint`/`TLS`/`Crawl`/`VulnScan`/`ASN`/`Generate`/`APIExtract`/`Fuzz`/`Brute`）在初始化时绑定一个能力实现和配置基线查询，在每次 `Execute` 时从作业的策略快照里叠加执行参数、代理、认证与强制策略，然后调用能力实现，并通过 `reduce.For` 选出的 Reducer 把结果转成 `asset.Finding` 交给 emit。它明确不访问 storage、不做资产 upsert、不解析目标、不实现具体协议；阶段输出写入只依赖注入的 `OutputStore`。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| exec.go | `Runner`/`OutputStore`/`Executor`/`Execute`/`sink`，策略快照解析 `policyOf`/`JobTimeout`，以及全部按能力构造的 `Resolve`…`Fuzz` |
| options.go | `ResolveQuery`…`FuzzQuery`/`BruteQuery` 查询构造器与按扫描覆盖 `overlay*Options` |
| exec_brute.go | `Brute` 构造器：弱口令爆破阶段（Optional 模板 + `capability.bruteforce.enabled` + 字典非空三重门） |
| exec_overlay.go | 把 `policy.ExecutionPolicy` 应用到各能力查询的 `apply*Execution`，以及 `authHeaders` |
| rate.go | `WithRate`、`throttle`、`groupOf`：按输入主机取令牌，组键为 IPv4 /24、IPv6 /48 或可注册域 |
| guard.go | 扫描侧出口与范围守卫 `guard`/`guardOf`/`hostAllowed`/`filterHosts`，通配符域名一律拒绝 |
| guardproxy.go | 按 (enforcement, upstream) 池化 `netx.GuardProxy`，引用计数 + 10 分钟空闲回收 |
| waf.go | `catchAllOrigin`/`fetchSignature`/`proxyTransport` 的 WAF/catch-all 探测（`dropCatchAllRoots` 在 exec.go；Crawl 不使用该预过滤） |
| record.go | `toRecords`：能力结果 → 下游阶段消费的强类型 `model.*Record` |
| export.go | `GuardProxyURL`、`HeadersFromAuth`：给截图等单目标工具复用同一守卫与认证渲染 |

## 对外契约（Use this package）

- `Executor.Execute(ctx, job, emit) error`：把 `job.Inputs` 反序列化为 `[]json.RawMessage`，执行绑定的 `Runner`，随后刷新该作业残留的阶段输出批。阶段输出按 256 条一批缓冲；`pendingFlush` 以 job ID 为键，避免同一 Executor 并发服务多个作业时互相覆盖尾批。解码失败、能力错误、输出写入失败都会返回错误，由 worker 决定重试。
- 构造器 `Resolve(r capability.DomainResolver, base capability.ResolveQuery) *Executor` 等：`base` 是配置基线，按扫描的策略通过 `overlay*Options` 与 `apply*Execution` 覆盖，只有非零字段生效。`WithOutputs(OutputStore)` 开启阶段输出；未调用时执行器只 emit 发现、不写下游记录。`WithRate(*rate.Controller, rate.Class)` 开启逐主机限速。

作业的输入记录类型由能力决定，`Execute` 只负责把它们从 JSON 解码成对应的 `model.*` 结构：

| 能力 | 输入记录 | 阶段输出（`toRecords`） |
|---|---|---|
| `resolve` | `model.ResolveName` | `model.ResolveRecord` |
| `subdomain` | `model.Target` | `model.SubdomainRecord` |
| `generate` | `model.ResolveName` | `model.SubdomainRecord`（source=`generate`） |
| `port_scan` | `model.PortTarget` | `model.PortRecord` |
| `http_probe` | `model.ProbeTarget` | `model.ProbeRecord` |
| `service_fingerprint` | `model.PortRecord` | `model.ServiceRecord`（喂给可选 brute 阶段；接线需 `WithOutputs(outputs)`） |
| `tls_inspect` | `model.TLSHost` | `model.TLSRecord` |
| `crawl` | `model.CrawlRoot` | `model.CrawlRecord` |
| `vuln_scan` | `model.VulnTarget` | 无（终态能力） |
| `asn_resolve` | `model.IPTarget` | `model.CIDRTarget` 列表 |
| `api_extract` | `model.CrawlRecord` | 无（三路 sink，分别产出 api/secret/domain 发现） |
| `fuzz` | `model.FuzzRoot` | 无（终态能力） |
| `brute` | `model.BruteTarget` | 无（终态能力；弱口令命中直接落 secret finding） |
- `JobTimeout(job *model.Job) time.Duration`：从策略快照的 `Timeout` 推导，取 `4×Timeout` 并夹在 2 分钟到 1 小时；快照缺 `Timeout` 时用 `DefaultJobTimeout = 15 * time.Minute`；策略快照损坏时返回 0（让执行器快速失败，不再叠加截止时间）。

策略快照 `jobPolicy` 的四个部分：内联的 `policy.ExecutionPolicy`（超时、并发、QPS/PPS、批大小、`ProxyURL`）、`capability` 子树（各能力的 `policy.*Options`）、`enforcement`（范围域名/CIDR、出口 allow/deny、`BlockedDomains`）与 `auth`（headers 与 cookies）。每个执行器都先调用 `policyOf`；能力选项解码失败直接返回错误，不会退化为零值查询。代理与认证的优先级是：作业快照 > 能力级查询；HTTP 在存在项目认证时整体替换能力级 headers。
- `GuardProxyURL(enforcement *policy.Enforcement, upstream string) (string, func(), error)`：返回带范围/出口守卫的本地代理 URL，调用方必须 defer release；同一 (规则集, 上游) 的监听器会被池化复用。
- `HeadersFromAuth(auth policy.AuthOptions) map[string]string`：把项目认证的 headers 与 cookies 合并成请求头，cookies 折叠为 `Cookie`；无内容返回 nil。

## 状态与生命周期

`Executor` 持有能力名、可选 `OutputStore`、`pendingFlush`（按 job ID，受 `sync.Mutex` 保护）、`Runner`、限速控制器与速率类别。`guardProxies` 是包级 `sync.Map`，按规则指纹与上游代理池化，引用计数归零后启动 10 分钟定时器，仍在空闲才关闭并从 map 删除；进程退出由 `cmd/xlens` 的 close 流程处理执行器与限速器。`waf.go` 的探测是作业级、按 origin 缓存的，没有跨扫描缓存。

## 不变量

1. exec 只做接线：它不 import `internal/storage`，不调用 `asset.Graph`/`AssetRepo`，所有发现只经 `emit` 进入 merger。
2. 所有发现都必须先经过 `reduce.For(capName)`；没有注册 Reducer 的能力会让 `sink` 直接报错，而不是静默丢弃。
3. 损坏的策略快照是硬错误：`policyOf` 不会回退到空策略，避免以放宽的强制边界运行作业。
4. 扫描侧守卫在发包边界“拒绝优先”：IP 先看显式 `DenyCIDRs`，再看 allow/默认策略；带 `*` 的域名永不通过；CIDR 目标必须完整落在允许范围内。
5. 项目/扫描认证优先于能力级 headers：`HTTP` 在 `authHeaders` 非 nil 时整体替换 `q.Headers`。
6. PD 参数不越过本包：对外只暴露 `capability.*` 查询结构与 `model.Job`，不暴露 ProjectDiscovery 类型。
7. 阶段输出缓冲达到 256 条时先 `AppendStageOutputs` 再 emit 当前结果；不足一批的尾批在 `Execute` 返回前由 `pendingFlush` 刷新，因此多数发现会先于阶段输出落库。输出写入失败会中止该次 sink 调用。

## 依赖

- 出：`internal/capability`（能力接口与查询/结果类型）、`internal/scanner/policy`、`internal/scanner/model`、`internal/scanner/reduce`、`internal/scanner/rate`、`internal/scanner/merger`（仅复用 `Scope`/`EgressPolicy` 做守卫）、`internal/core/asset`（`NormalizeOrigin`）、`internal/netx`（GuardProxy）。
- 入：`cmd/xlens`（`buildExecutors` 装配全部执行器）、`internal/scanner/worker`（`JobTimeout`）、`internal/service/screenshot.go`（`GuardProxyURL`/`HeadersFromAuth`）。
- 红线：depguard 未对本包设专门规则；工程约定是只依赖 `capability` 接口与 scanner 内部包，不 import 具体适配器或 storage，能力实现从外部注入。当前非测试源码已满足。

## 失败模式与日志

- 能力错误原样返回，worker 以 `retry=true` 失败作业；只有 `APIExtract` 在“子上下文超时但父上下文仍存活”时返回 nil（预算内尽力而为，保留已 emit 的发现）。
- 守卫拒绝的目标被过滤后若为空，执行器返回 nil（作业正常完成，不产生发现）。
- 守卫代理启动失败返回 `start guard proxy: ...`；不支持代理协议时 WAF 探测返回错误并保守地“不丢弃”。
- 守卫代理的 `release` 必须通过 defer 执行；提前返回而漏放会让引用计数长期不为零，监听器无法被空闲回收。
- 作业目标被每作业上限截断（`sensitive_scan` 500、`page_fetch` 200、`api_extract` 站点根 200）时必然 `slog.Warn("job targets truncated by per-job bound")`，带 `scan`/`stage`/`job`/`kept`/`dropped` 键；只记数量，绝不携带目标 URL 或正文内容。
- 输入记录解码失败（JSON 形状与 `InputKind` 不匹配）直接返回 `decode` 错误，作业按普通失败重试。
- 能力选项叠加（`overlayExtractOptions`）：快照中**显式存在**的 bool 键（true 或 false）双向覆盖接线基线——recon 固定 recipe 在 api 阶段钉 `{"secrets": false}` 使旧 secret sink 不执行（sensitive_scan 独占挖掘），原子 `capability_run`（快照无该键）不受影响，保持接线默认；非 bool 值按原有严格语义直接报解码错误。
- 同页多发现共享一份证据：`SensitiveScan` 仅把 Content 交给该页第一条 emit 的发现，其余发现只带 `BodyHash`（reducer 仍写入 `attrs.body_hash`），逐条路径和微批路径都只写一次 `content_blob`。
- 日志主要来自守卫代理与守卫决策的上层；本包本身除依赖包外还有截断 Warn 与敏感抓取失败 Warn。

## 测试

- `exec_test.go`/`exec_more_test.go`/`exec_fingerprint_test.go`：各能力端到端（假能力实现）。
- `exec_policy_test.go`/`exec_overlay_test.go`/`options_test.go`：损坏快照失败、执行参数叠加、零值保留默认。
- `exec_proxy_test.go`/`guard_test.go`/`waf_test.go`：代理注入、范围/出口拦截、catch-all 过滤（其中 `TestCatchAllProbeRealServer` 依赖本机 HTTP，测试通过 `SetWAFProbeEnabled(false)` 关闭）。
- `auth_propagation_test.go`/`auth_test.go`：认证传播到全部能力；`sink_concurrent_test.go`：并发作业尾批互不覆盖；`guardproxy_pool_test.go`：代理池复用与回收。

## 已知限制与技术债

- `APIExtract` 直接 `context.WithTimeout(ctx, jp.Timeout)`；若快照缺失 `Timeout`（为 0）会立即到期，可能静默跳过抽取。依赖预设总是填写执行超时才安全。
- `VulnScan`/`Fuzz` 的 catch-all 探测是“激进但需用户开启”的启发式，对返回相同页面的正常站点可能误杀。
- 守卫代理池的 10 分钟空闲宽限期内仍持有监听器；大量不同 (规则集, 上游) 组合会短期占用端口，虽已比旧实现可控。
- `Runner` 类型是导出契约，但本包没有通用 `New`；新增能力需同时补构造器、`toRecords` 分支与 reducer 注册。
- `throttle` 在把整批交给能力之前一次性按主机取令牌；超大批次会在真正发包前长时间占用令牌，且取消时已取令牌不退。
- `APIExtract` 的站点发现根硬上限为 `maxExtractSites = 200`，超出部分不会抓取，属有意限流但不可按项目配置；截断会以 Warn 暴露（`kept`/`dropped`），不再是静默行为。同类上限：`sensitive_scan` 每作业 500 目标、`page_fetch` 每作业 200 目标。
- `VulnScan` 的 catch-all 探测每个 origin 会额外发两次随机路径请求；目标很多时这部分开销不可忽略，但只发生在 vuln/fuzz 能力内。

## 延伸阅读

- [../reduce/README.md](../reduce/README.md)、[../merger/README.md](../merger/README.md)、[../rate/README.md](../rate/README.md)
- [../model/README.md](../model/README.md)、[../../../docs/module-map.md](../../../docs/module-map.md)
