# internal/adapter — ProjectDiscovery 适配器层与 PD 边界

> 分层与依赖红线见 [docs/module-map.md](../../docs/module-map.md)；仓库总览见 [README.md](../../README.md)。
> 本目录不是 Go 包（根目录没有 `.go` 文件），每个子目录才是独立包。适配器不得 import `internal/api`、`internal/mcp`、`internal/service`；`internal/core` 与 `internal/capability` 不得 import `github.com/projectdiscovery`。

## Summary

本目录把 ProjectDiscovery 及其它第三方引擎封装成 `internal/capability` 里定义的项目无关能力契约：子域枚举、DNS 解析、子域变异、端口扫描、服务指纹、HTTP 探测、TLS 采集、爬取、漏洞扫描、API 提取、目录 fuzz、CIDR 计算与 ASN 查询。适配器负责把能力查询翻译成引擎参数、把引擎回调归一化成 `capability.*` 结构体，并把错误/降级行为收敛在这一层。

> **敏感检测核心已不在本目录**：纯 Go、零外联的检测引擎
> （`Engine`/`NewEngine`/`Scan`、内置+自定义规则目录、关键词预筛、PDF 文本提取）
> 属于 capability 域的**纯检测实现**，位于
> `internal/capability/sensitive`（service/api 可直接消费，见 internal/arch 分层测试）。
> 本层保留的边界不变：页面**抓取**等网络 I/O 仍在 `pagefetch` 适配器与
> `scanner/exec` 执行器侧，`sensitive_scan` 的有界正文获取通过
> `capability.SensitiveFetcher` 注入，与迁移前完全一致。

它不负责计划与调度（`internal/scanner/planner`、`scheduler`）、不负责范围与限速裁决（`internal/scanner/exec` 的 guard 与 `rate`）、不负责结果入库（`internal/scanner/reduce`/`merger`），也不把任何 PD 类型暴露给上层。对外最重要的形态是：每个适配器一个 `New(...)` 构造器，外加一个 `internal/capability` 接口实现。

在主链路中，适配器位于 `worker → exec → adapter` 的最末端：`internal/scanner/exec` 的能力构造器（如 `exec.Resolve`）持有能力接口，真正的引擎实例由 `cmd/xlens` 注入。`mapcidr` 是例外，它实现 `capability.CIDRTool`，由 `planner.New(mapcidr.New())` 在规划阶段使用。

## 文件清单

| 目录 | 职责 |
|---|---|
| adapterpool/ | 按 options 哈希缓存并独占复用重型 runner 的泛型池 |
| subfinder/ | `capability.SubdomainEnumerator`：被动词典子域枚举 |
| dnsx/ | `capability.DomainResolver`：DNS 解析、CDN/通配符判定、可选 bulkdns 加速 |
| naabu/ | `capability.PortScanner`：端口扫描（connect/SYN） |
| fingerprintx/ | `capability.ServiceFingerprinter`：非 HTTP 服务协议识别 |
| httpx/ | `capability.HTTPProber`：HTTP 探测与技术/响应头采集 |
| tlsx/ | `capability.TLSInspector`：TLS 证书与指纹采集 |
| katana/ | `capability.WebCrawler`：站点爬取与表单/JS 端点提取 |
| nuclei/ | `capability.VulnerabilityScanner`：模板化漏洞扫描 |
| apiextract/ | `capability.APIExtractor`：OpenAPI/GraphQL/JS 端点提取 |
| httpfuzz/ | `capability.WebFuzzer`：进程内目录/内容 fuzz |
| brutusx/ | `capability.CredentialBruter`：弱口令字典爆破（praetorian-inc/brutus 引擎，fingerprintx 服务名 → brutus 协议映射） |
| mapcidr/ | `capability.CIDRTool`：CIDR 展开、合并、拆分、相减与计数 |
| asn/ | `capability.ASNResolver`：基于 Team Cymru TXT 的 IP/ASN 查询 |
| bulkdns/ | 大 batch DNS 加速器（DoH 优先），不实现能力接口，供 dnsx 调用 |
| dictionary/ | 平台字典注入层：`Brute` 纯 Go 子域爆破生成器（word×root）+ `Generator`/`Fuzzer` 把 PostgreSQL 字典词条注入查询 |

## 对外契约（Use this package）

### 公共 Adapter 形态

- 构造器统一为 `New(cfg Config, log *slog.Logger) *Adapter`（`dnsx`、`asn`、`tlsx` 额外返回 `error`，`mapcidr` 无 Config）。`Config` 零值由构造器补齐默认值；`log == nil` 时回退 `slog.Default()`。
- 对外只暴露能力接口方法（如 `Enumerate`、`Resolve`、`Scan`、`Fingerprint`、`Generate`、`Expand`），参数与返回值全部是 `capability` 类型或基础类型。PD 的 runner、`Options`、结果结构体只作为未导出字段存在。
- 能力方法都接收 `emit func(capability.X) error`；emit 返回错误时必须停止后续发射并把它作为方法返回值，ctx 取消时优先返回 `ctx.Err()`。
- 多数适配器在包级 `sync.Once` 中把 `gologger` 调到 `levels.LevelError`，避免 PD 引擎向 stderr 输出。

能力映射（接口均真实存在于 `internal/capability`）：

| capability 接口 | 方法 | 实现包 |
|---|---|---|
| `SubdomainEnumerator` | `Enumerate(ctx, SubdomainQuery, emit)` | subfinder |
| `DomainResolver` | `Resolve` / `IsWildcard` | dnsx |
| `SubdomainGenerator` | `Generate(ctx, GeneratorQuery, emit)` | dictionary（纯 Go word×root） |
| `PortScanner` | `Scan(ctx, PortScanQuery, emit)` | naabu |
| `ServiceFingerprinter` | `Fingerprint(ctx, FingerprintQuery, emit)` | fingerprintx |
| `HTTPProber` | `Probe(ctx, ProbeQuery, emit)` | httpx |
| `TLSInspector` | `Inspect(ctx, TLSQuery, emit)` | tlsx |
| `WebCrawler` | `Crawl(ctx, CrawlQuery, emit)` | katana |
| `VulnerabilityScanner` | `Scan(ctx, VulnScanQuery, emit)` | nuclei |
| `APIExtractor` | `Extract(ctx, ExtractQuery, ...)` | apiextract |
| `WebFuzzer` | `Fuzz(ctx, FuzzQuery, emit)` | httpfuzz（dictionary 包装） |
| `CIDRTool` | `Expand`/`CoalesceIPs`/`RangeToCIDRs`/`Subtract`/`Split`/`AddressCount` | mapcidr |
| `ASNResolver` | `ResolveIP` / `ResolveASN` | asn |

### options-hash 复用（adapterpool）

重型引擎不是每个 job 重建。`adapterpool.Pool[T].Acquire(key, build)` 按调用方拼出的 options 哈希取一个实例，池空时用 `build` 构造；`Release` 把实例放回它自己的 key 对应的 `sync.Pool`。key 必须覆盖所有会改变引擎行为的选项：`dnsx` 用 `resolvers|types|timeout`，`subfinder` 用 `sources|timeout|proxy`。一次 checkout 只属于一个 job，因此适配器可以安全地在该实例上替换回调（subfinder 的 `ResultCallback`）而不加锁共享。详见 [adapterpool/README.md](./adapterpool/README.md)。

### 接入 exec 与 Runner 注册

- `internal/scanner/exec` 为每个能力提供构造器：`exec.Subdomain`、`exec.Resolve`、`exec.Port`、`exec.Fingerprint`、`exec.Generate`、`exec.ASN`、`exec.Fuzz` 等，返回 `*exec.Executor`（实现 `model.Executor`，`Capability()` 返回能力名）。构造器接收能力接口与一份基础查询，基础查询由 `exec.SubdomainQuery`、`exec.ResolveQuery`、`exec.PortQuery`、`exec.FingerprintQuery`、`exec.GeneratorQuery`、`exec.FuzzQuery` 从 policy 生成。
- job 执行时 `exec.Executor` 解码 stage 输入，用 overlay 函数叠加任务级 policy（并发、超时、PPS），再调用能力方法。代理在 exec 层注入：subdomain/port/fingerprint 直接带 `jp.ProxyURL`，HTTP/crawl 等走 per-policy guard proxy。
- 装配点唯一：`cmd/xlens` 的 `buildExecutors` 构造适配器、拼出 `map[string]model.Executor`；`sch.WithCapabilities(execCaps(execs))` 让没有 executor 的可选阶段自动跳过。`mapcidr` 不进 exec 表，而是 `planner.New(mapcidr.New())`。
- 新增适配器的顺序：在 `internal/capability` 选/加接口 → 新建子包实现接口（不泄露 PD 类型）→ 在 `exec` 加构造器与查询 builder → 在 `buildExecutors` 注入并在 `config.Config` 加 `adapters.*` 配置与默认值 → 补 README/测试。

## 状态与生命周期

适配器实例由 `buildExecutors` 创建一次并随进程存活。持有运行期状态的有：`subfinder`（adapterpool + 每 job 独占 runner）、`dnsx`（base client、client pool、10 分钟通配符缓存、bulk 加速器、可选 CDN matcher）、`asn`（限速器 + 24 小时 IP/ASN 缓存）、`naabu`/`fingerprintx`（每 job 临时创建引擎并在结束时 `Close`）。`nuclei` 通过 `buildExecutors` 返回的 `closers` 关闭。适配器本身没有关闭方法；进程退出依靠 ctx 取消与 `defer Close()`。

## 不变量

1. PD 类型不得出现在导出签名中。破坏后果：`internal/capability` 与 `internal/core` 会被 depguard 拒绝，或把 PD 版本耦合泄漏到 planner/reduce。
2. 适配器只能返回 `capability` 归一化结构体，不得把 PD 的 `HostResult`、`DNSData` 等继续向上传递；否则 reducer 与 exec 的契约失效。
3. 代理只按引擎真实能力生效：subfinder 仅 http/https，naabu 仅 socks5 且非 SYN，fingerprintx 不支持代理。不支持的组合必须告警后直连，不能静默假装走代理。
4. 超时要区分“单次操作超时”和“job 预算”：naabu 的 `Config.Timeout` 是每端口 connect 超时，`q.Timeout` 不得映射过去；subfinder 的 `sourceTimeout` 取 job 与源超时的较小值。
5. 构造器必须在 `cmd/xlens` 调用；`internal/service` 不能 import 本目录（depguard `service-no-adapter`）。

## 依赖

- 出：`internal/capability`（契约与查询/结果类型）、`internal/adapter/adapterpool`（runner 复用）、`internal/netx`（代理 scheme 判定）、`internal/core/cdn`（`cdn.MatchFunc` 自定义 CDN 规则），以及各子包自己的 PD 库。
- 入：`cmd/xlens`（唯一装配点，`buildExecutors` 与 planner 注入）；`internal/scanner/exec` 只依赖 `capability` 接口而非具体适配器；测试文件直接引用子包。
- 红线：本目录禁止反向依赖 `internal/api`、`internal/mcp`、`internal/service`（`.golangci.yml` 的 `adapter-no-upper`）。未发现违例。

## 失败模式与日志

- 引擎初始化失败：构造器返回 error，`buildExecutors` 中止启动（`dnsx`、`tlsx`）或降级删除该能力（`asn` 失败时删除 `asn_resolve` executor 并记 Warn）。
- 单条目标失败：多数适配器按“跳过”处理（DNS 无应答、端口拒绝、指纹未识别），不终止整个 job；只有 ctx 取消向上冒泡。
- 部分引擎会 recover panic：`dnsx` 记录 `"dnsx worker panic"` 并转成错误，`naabu` 记录 `"naabu panic"`，`fingerprintx` 记录 `"fingerprintx worker panic"`。
- 代理 scheme 不支持：`slog` Warn，键为 `proxy_scheme`（subfinder）、`scheme`（naabu）、`proxy`（fingerprintx）。
- bulk 加速失败：`dnsx` 记 `"bulk acceleration failed, falling back to native resolve"`，键 `err`；ctx 已取消时直接返回 `ctx.Err()`，不再启动第二条解析路径。

## 测试

- `mapcidr/adapter_test.go`：纯逻辑覆盖 Expand/Coalesce/Range/Subtract/Split。
- `dnsx/accel_test.go`、`cdn_test.go`、`resolvers_test.go`：用假加速器、假 CDN matcher 与临时 resolv.conf，不依赖公网。
- `subfinder/timeout_test.go`：只测 `sourceTimeout` 边界。
- `naabu/adapter_test.go`：`resolvePortTargets` 的解析与名称保留。
- `fingerprintx/adapter_test.go`：本地假 SSH listener；`TestFingerprintSSH` 可用 `-skip` 跳过网络监听。
- `bulkdns/bulkdns_test.go`：`httptest` 假 DoH，校验并发上限与失败切换。
- 缺失：`asn` 无直接测试。建议补 ASN TXT 解析（尤其 `ResolveASN` 的 Prefixes）。`dictionary` 已有注入层测试（`dictionary/dictionary_test.go`）。

## 已知限制与技术债

- `internal/scanner/pipeline` 定义了 `cidr_expand` 能力名（`CapCIDRExpand`），但本层没有对应 executor，`mapcidr` 只被 planner 用于目标展开；`cidr_expand` 阶段若被计划出来将没有执行者。现状与文档“CIDR 展开适配器”容易混淆，待确认是保留 planner 内展开还是补 executor。
- `dnsx.Adapter.SetMatcher` 存在但 `cmd/xlens` 只调用了 `reduce.SetCDNMatcher`；自定义 CDN 规则目前只在 reducer 生效，dnsx 自身的 `SetMatcher` 未被装配（疑似遗漏，若装配会造成双重判定，但结果一致）。
- `adapterpool` 的 `sync.Pool` 没有容量上限，key 随选项组合增多时会累积空闲 runner；当前 key 的取值空间有限，暂未造成问题。
- `fingerprintx` 在 worker panic 时返回 `ctx.Err()`，若 ctx 未取消则得到 nil，panic 被吞掉只留日志；调用方无法感知这次失败。建议改为返回显式错误。
- `dictionary.Fuzzer.Configured` 仍保留转发语义（httpfuzz 恒可用），当前无调用方；注入层测试覆盖了它。
- `asn.ResolveASN` 解析 Team Cymru ASN TXT 时没有填充 `Prefixes`，而 `internal/service/scan.go` 的 `expandASNs` 依赖 `rec.Prefixes` 展开 CIDR；按现状 ASN 目标可能展开为空，属于疑似缺陷，需以实际 TXT 返回核对后再修。

## 延伸阅读

- [adapterpool/README.md](./adapterpool/README.md)：options-hash 池的精确语义。
- [../capability/README.md](../capability/README.md)：所有能力契约的定义。
- [../scanner/exec/README.md](../scanner/exec/README.md)：Runner 构造、overlay 与代理注入。
- [../../docs/module-map.md](../../docs/module-map.md)：分层与 depguard 红线。
