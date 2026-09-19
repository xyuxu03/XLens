# XLens 总体架构设计（第一阶段）

| | |
|---|---|
| 状态 | 已评审通过（决策记录见 §12） |
| 日期 | 2026-09-19 |
| 范围 | 源码分析 + 架构设计 + 技术选型 + 实施计划（另见 `implementation-plan.md`） |
| 核心原则 | **XLens 拥有统一的资产模型、任务模型和能力接口，ProjectDiscovery 只是底层能力实现** |

---

## 1. 背景与目标

XLens 是面向 AI Agent 的资产发现 / 资产情报平台：

- 统一封装 ProjectDiscovery 全家桶能力（被动情报、DNS、端口、HTTP、TLS、爬虫、漏扫、OOB）
- 双入口：人工 Web 操作（REST）+ Agent MCP 调用，共用同一 Core
- 资产自动成图：Domain → Subdomain → IP → Port → Service → URL → Technology → Endpoint → Vulnerability，并支持反哺回路（TLS SAN 发现新域名后重新进入发现流程）
- 单机 MVP 起步，架构预留横向扩展

第一阶段非目标：分布式多节点、多租户、漏洞利用、前端实现（仅定技术方向）。

## 2. 设计原则

1. **依赖倒置**：core 只依赖 capability 接口（ports）；所有 ProjectDiscovery 类型被限制在 adapter 层内，不外泄到上层。
2. **零 fork、零源码复制**：12 个参考项目全部走 Go dependency（库）或数据依赖，已逐个源码验证可行。
3. **API 即产品**：REST 与 MCP 是同一 service 层的两个薄壳，工具语义 = 能力语义，绝不暴露 PD CLI 参数。
4. **Agent 安全优先**：scope 守卫、速率限制、安全模式、审计在 service 层强制执行，Agent 无法绕过。
5. **流式优先**：每条 finding 到达即入库（幂等 upsert），天然支持部分结果、取消保留、实时进度。

## 3. 总体架构

```
┌──────────────────────┐        ┌──────────────────────┐
│  Web UI (SPA, 后期)   │        │  AI Agent (MCP Client)│
└─────────┬────────────┘        └───────────┬───────────┘
          │ REST + SSE                       │ MCP (stdio / streamable-http)
┌─────────▼───────────────────────────────────▼─────────┐
│ API 层（薄传输层，无业务逻辑）                          │
│   ├─ REST: Gin, /api/v1, OpenAPI 3.1                   │
│   └─ MCP : modelcontextprotocol/go-sdk, tools→service  │
├─────────────────────────────────────────────────────────┤
│ 应用服务层 service（REST 与 MCP 唯一的共用水位）          │
│   ProjectService / AssetService / TaskService /         │
│   DiscoveryService / QueryService                      │
├─────────────────────────────────────────────────────────┤
│ XLens Core（纯领域层，零 ProjectDiscovery import）       │
│   ├─ asset    资产模型 / 归一化 / 幂等 upsert / scope 守卫 │
│   ├─ task     Task→Job 引擎 / worker 池 / 重试 / 取消     │
│   ├─ pipeline recipe 模板 + 事件触发规则                  │
│   └─ event    事件总线（进度 / 新发现 → SSE）             │
│   依赖倒置：core 只依赖 capability 接口                   │
├─────────────────────────────────────────────────────────┤
│ Capability 接口层（ports，XLens 自有契约，零 PD 依赖）    │
│   SubdomainEnumerator / DomainResolver / PortScanner     │
│   HTTPProber / TLSInspector / SubdomainGenerator        │
│   CIDRTool(mapcidr) / ASNResolver(自实现)                │
│   WebCrawler(二期) / VulnScanner(二期) / OOBDetector(二期) │
├─────────────────────────────────────────────────────────┤
│ Adapter 层（防腐层，实现 capability，包裹 PD 库）         │
│   subfinder│dnsx│httpx│tlsx│naabu│alterx│mapcidr         │
│   asn(自实现 Cymru DNS WHOIS)│nuclei(二期)│interactsh(二期) │
├─────────────────────────────────────────────────────────┤
│ Infrastructure                                          │
│   PostgreSQL 16 │ 队列(进程内→Asynq) │ 配置/日志/SSE     │
└─────────────────────────────────────────────────────────┘
```

### 3.1 分层职责

| 层 | 职责 | 禁止 |
|---|---|---|
| api / mcp | 协议解析、鉴权、SSE/transport | 业务逻辑、直接调 adapter |
| service | 用例编排、鉴权后的安全控制（scope/限速/安全模式）、事务边界 | import adapter 细节 |
| core.asset | 实体、归一化、value-hash 去重、upsert 语义、scope 判定 | import projectdiscovery/* |
| core.task | 状态机、Job DAG、worker 池、重试/超时/取消 | 直接操作存储细节（经 repo 接口） |
| core.pipeline | recipe 定义、触发规则、反哺回路收敛 | — |
| capability | 接口 + XLens 自有 DTO 定义 | 任何实现 |
| adapter | PD 库调用、PD 类型→XLens DTO 转换、生命周期管理（Close/ctx） | PD 类型外泄 |

### 3.2 依赖规则（golangci-lint depguard 编译期强制）

```
api/mcp      → service
service      → core + capability
core         → capability（禁止 projectdiscovery/*）
adapter/*    → capability + 对应 PD 库（禁止 import core 内部包反向依赖）
组装          → cmd/xlens/main.go（wire 注入）
```

## 4. 技术选型

| 项 | 选型 | 理由 |
|---|---|---|
| 后端语言 | **Go ≥ 1.26** | PD 依赖 go directive 已到 1.25/1.26；进程内嵌入零开销 |
| REST | **Gin** + OpenAPI 3.1（oapi-codegen 可选） | 中间件生态成熟；SSE 简单 |
| MCP | **`modelcontextprotocol/go-sdk`**（官方） | stdio + streamable-http 双 transport |
| 存储 | **PostgreSQL 16** + **sqlc** + **goose** | 关系+JSONB；资产图用边表；类型安全 SQL |
| 队列 | MVP：**进程内 worker pool**（chan + semaphore，按 capability 分池）；二期 Asynq+Redis | 单机起步，按队列抽象预留接口 |
| 日志/配置 | **slog** / **koanf**（YAML + env） | 标准库化 |
| 测试 | testify + testcontainers-go（Postgres）；网络冒烟测试 env 门控 | 见实施计划 |
| 前端（后期） | **Vue 3 + TS + Vite + Naive UI**（vue-pure-admin / vben-admin 模板）+ ECharts + AntV G6 | 后台管理模板成熟，表格/任务密集型 UI 成本最低；团队已 React 则 antd pro 同等可行。前端只做 UI + API 调用，无任何扫描逻辑 |

## 5. ProjectDiscovery 集成矩阵

### 5.1 结论总览

**12/12 项目全部以 Go dependency（库或数据）接入：0 fork、0 源码复制。**
其中 asnmap 因外部服务依赖被否决（见决策 D4），ASN 能力自实现；interactsh 为可选组件默认关闭。

| # | 项目 | 用途 | 验证结论 | 集成方式 | Adapter | Fork | 复制源码 |
|---|---|---|---|---|---|---|---|
| 1 | subfinder | 被动子域枚举 | runner-embeddable（官方 examples 即库用法） | Go dep | ✅ SubfinderAdapter | ❌ | ❌ |
| 2 | dnsx | DNS 解析/探测 | library-ready（`libs/dnsx`） | Go dep | ✅ DnsxAdapter | ❌ | ❌ |
| 3 | naabu | 端口扫描 | runner-embeddable（`pkg/runner` + OnResult） | Go dep | ✅ NaabuAdapter（MVP connect 模式） | ❌ | ❌ |
| 4 | httpx | HTTP 探测/指纹/CDN/WAF | runner-embeddable（OnResult + DisableStdout） | Go dep | ✅ HttpxAdapter | ❌ | ❌ |
| 5 | tlsx | TLS/证书检查 | library-ready（`pkg/tlsx`，httpx 本身就在用） | Go dep | ✅ TlsxAdapter | ❌ | ❌ |
| 6 | katana | Web 爬取 | library-ready（standard 引擎纯 Go，headless 可选） | Go dep（**锁定 commit**，dev 版 API 与已发布版不兼容） | ✅ KatanaAdapter（二期） | ❌ | ❌ |
| 7 | alterx | 子域变形生成 | library-ready（根包 Mutator，纯内存） | Go dep | ✅ AlterxAdapter | ❌ | ❌ |
| 8 | mapcidr | CIDR/IP 数学 | library-ready（根包纯函数，零副作用） | Go dep（core/transform 直接调用） | 薄封装即可 | ❌ | ❌ |
| 9 | **asnmap** | ASN 查询 | **否决：强依赖 asn.projectdiscovery.io + PDCP key，无离线模式** | **不引入** | **自实现 AsnAdapter（Cymru DNS WHOIS）** | ❌ | ❌ |
| 10 | nuclei 引擎 | 漏洞扫描 | library-ready（`lib/nuclei` 一等公民 SDK） | Go dep（二期） | ✅ NucleiAdapter | ❌ | ❌ |
| 11 | nuclei-templates | 模板语料 | 纯数据（≈13,800 YAML，MIT，含 checksum 清单） | **数据依赖**：git release 同步 + 版本 pin | TemplateSyncer（非 adapter） | ❌ | ❌（仅缓存数据目录） |
| 12 | interactsh | OOB 盲检测 | client 库可用；server 需独立基础设施 | Go dep（**可选，默认关闭**） | ✅ InteractshAdapter（二期） | ❌ | ❌ |

### 5.2 关键 API 证据（源码逐项验证）

**subfinder** — `github.com/projectdiscovery/subfinder/v2`
- `pkg/runner`：`NewRunner(*Options)`、`EnumerateSingleDomainWithCtx(ctx, domain, writers)`、`Options.ResultCallback func(*resolve.HostEntry)`（流式回调）、`Options.RemoveWildcard`（active 校验）
- `pkg/passive`：低层 SDK（53 个被动源，`NewWithProviderConfig` 可编程注入 API keys）
- 注意：不调 `ParseOptions()`（CLI 专用，含 os.Exit）；直接构造 `Options`；一半被动源需 provider API keys（YAML `map[string][]string`）

**dnsx** — `github.com/projectdiscovery/dnsx/libs/dnsx`
- `New(Options) (*DNSX)`、`Lookup(hostname) ([]string, error)`、`QueryMultiple(hostname) (*retryabledns.DNSData, error)`（含 PTR 反查）、`Trace`、`AXFR`、`CdnCheck`
- 缺口：lib 无 ctx、无 wildcard 检测、无爆破（均在 internal/）→ **adapter 自补**：ctx 超时包装 + `projectdiscovery/utils/dns/wildcard` 过滤

**naabu** — `github.com/projectdiscovery/naabu/v2/pkg/runner`
- `NewRunner(*Options)`、`RunEnumeration(pctx context.Context)`、`Close()`、`Options.OnResult result.ResultFn`（`HostResult{Host, IP, Ports}`）
- 扫描类型：SYN（需 root/CAP_NET_RAW + libpcap cgo）与 CONNECT（无特权）；`NewScanner` 在无特权时自动 SYN→CONNECT 降级；`DisableStdout` 供 SDK 使用
- 官方 README 有 "as library" 章节

**httpx** — `github.com/projectdiscovery/httpx/runner`
- `New(*Options)`、`RunEnumeration()`、`Close()`、`Options.OnResult OnResultCallback func(Result)`、`DisableStdout`
- `Result` 含：URL/StatusCode/Title/**Technologies**(wappalyzergo)/**CDN/CDNName**(cdncheck)/WebServer/A/AAAA/CNAMEs/`TLSData *clients.Response`(即 tlsx)/JarmHash/ASN/FaviconHash…
- 注意：OnResult 在输出 goroutine 内串行调用 → adapter 内快速消费转 channel

**tlsx** — `github.com/projectdiscovery/tlsx/pkg/tlsx`
- `New(*clients.Options) (*Service)`、`Connect(host, ip, port) (*clients.Response, error)`
- `Response` 含：**SubjectCN、SubjectAN(SANs)**、IssuerDN/CN、NotBefore/NotAfter、Expired/SelfSigned/MisMatched、FingerprintHash、JarmHash、Ja3/Ja3s、TLSVersion/Cipher
- 缺口：pkg 层无并发 fan-out（CLI 在 internal/）→ adapter 驱动并发；openssl 模式需外部二进制（不用，用 ctls/auto）

**katana** — `github.com/projectdiscovery/katana`（dev 版，**API 与 v1.x 不兼容，锁 commit**）
- `types.NewCrawlerOptions(*types.Options)` → `standard.New(*types.CrawlerOptions)` → `crawler.Crawl(url)`；`Options.OnResult func(output.Result)`、`Options.Context`
- standard 引擎纯 Go（net/http + goquery），零浏览器；headless/hybrid 走 go-rod（默认不用，开启需显式配置 Chrome，禁自动下载）

**alterx** — `github.com/projectdiscovery/alterx`（根包；旧 `perms.NewPermutation` 已移除）
- `New(*Options) (*Mutator)`、`Execute(ctx) <-chan string`；输入 = 已发现子域样本 + 可选词表/模式（内嵌默认值），输出 = 去重后的候选 FQDN 流

**mapcidr** — `github.com/projectdiscovery/mapcidr`（根包纯函数）
- 常用：`IPAddresses(IPAddressesAsStream)`、`CoalesceCIDRs`（聚合）、`GetCIDRFromIPRange`、`RemoveCIDRs`（集合差）、`SplitByNumber/SplitN`、`ShuffleCidrsWithSeed`（O(1) 内存全遍历）；旧名 `Expand/Aggregate/Filter` 已不存在

**nuclei 引擎** — `github.com/projectdiscovery/nuclei/v3`（MIT，go 1.26）
- SDK：`nuclei "github.com/projectdiscovery/nuclei/v3/lib"`
  ```go
  ne, _ := nuclei.NewNucleiEngineCtx(ctx,
      nuclei.WithTemplatesOrWorkflows(nuclei.TemplateSources{Templates: []string{tmplDir}}),
      nuclei.WithTemplateFilters(nuclei.TemplateFilters{Severity: "critical", Tags: []string{"cve"}}),
      nuclei.WithInteractshOptions(nuclei.InteractshOpts{NoInteractsh: true}), // OOB 关闭时
      nuclei.DisableUpdateCheck(),                    // 完全离线
      nuclei.WithResultCallback(func(e *output.ResultEvent) { ... }))
  ne.LoadTargets(targets, false)
  ne.ExecuteCallbackWithCtx(ctx, nil)  // 取消时返回 ctx.Err()
  defer ne.Close()
  ```
- 并发任务用 `NewThreadSafeNucleiEngineCtx` + `ExecuteNucleiWithOptsCtx`；`ResultEvent` 含 TemplateID、Info(severity/tags)、Host、Matched、IP、CURLCommand、Interaction(OOB)
- 安全性（SDK 默认即安全）：headless/code/file/self-contained 模板**默认不启用**；`.nuclei-ignore` 排除 dos/fuzz/bruteforce；`WithSandboxOptions` 可限制本地网络访问
- 隔离：`NUCLEI_CONFIG_DIR` 重定向到 XLens 数据目录；模板目录由 TemplateSyncer 管理；`DisableUpdateCheck` 阻止联网更新

**nuclei-templates** — 纯数据
- ≈13,800 个 YAML（http 11,364 / cloud 663 / file 447 / code 304 / network 282 / dast 251 …），`cves.json` 索引 + `templates-checksum.txt` 完整性清单，`profiles/` 含 21 个扫描画像，MIT（含 2025 版 LICENSE）
- 管理方式：`tools/tmpl-sync` 从 git release 同步到数据目录（pin 版本 + checksum 校验），XLens 不 vendor 源码、不修改模板

**interactsh** — `github.com/projectdiscovery/interactsh/pkg/client`（MIT）
- `New(*Options)`（自动注册）、`URL()`（生成 OOB payload 域名）、`StartPolling(d, cb)` / `StopPolling()` / `Close()`（有状态机，必须按序）
- 公共 oast.* 服务现需 PDCP API key → **默认关闭；开启时建议自托管 server**（独立 Docker 部署：需专用域名 + DNS 委派 + 公网 53/80/443/25，不在 XLens 进程内）

### 5.3 ASN 能力自实现方案（替代 asnmap）

**AsnAdapter（internal/adapter/asn）— Team Cymru DNS WHOIS**（纯 DNS、无 HTTP API、无 key、无外部服务依赖）：

```
IP → ASN/prefix : TXT 查询 <倒序IP>.origin.asn.cymru.com
                  → "13335 | 8.8.8.0/24 | US | arin | 2014-09-12"
ASN → org/country: TXT 查询 as13335.asn.cymru.com
                  → "13335 | US | arin | 2000-01-01 | GOOGLE"
底层: retryabledns（已在依赖树内，dnsx lib 同款）
```

- 批量策略：去重 + 进程内缓存（ASN 变化慢，TTL 长缓存）+ 限速（Cymru DNS WHOIS 服务要求低速率，≤60 qpm，超限退避）
- **MVP 边界**：IP→ASN 标注 + ASN 实体画像（org/country）即可满足资产画像
- **ASN→BGP 宣告网段扩张**（IP 段发现新入口）不在 MVP：Phase 2 离线导入 RouteViews / RIPE RIS MRT dump 到本地表（自托管、可配置第三方 provider 默认关闭）

### 5.4 依赖治理

- **工具链**：Go ≥ 1.26（PD go directive 1.25–1.26）
- **版本漂移**：PD 内部库存在小版本差（utils 0.11.2/0.11.3、gologger、ratelimit、retryabledns 1.0.115/1.0.116），Go MVS 自动取高版本；上线前跑全能力冒烟
- **katana**：dev 分支 API 与已发布版不兼容 → go.mod 用 pseudo-version 锁 commit
- **nuclei 依赖树重**（goja/rod/SQL 驱动/kerberos…）→ Phase 2 才引入，MVP 构建保持轻量；构建缓存 + 分阶段 Dockerfile
- **gologger 全局噪音**：所有 adapter 初始化时统一配置（silent / 重定向 slog）
- **XDG 副作用**：nuclei（`NUCLEI_CONFIG_DIR`）等在进程启动时统一重定向到 `XLENS_DATA_DIR`，隔离容器环境

## 6. Asset Model

### 6.1 实体与 ID

统一资产表 + 类型字段；`id = sha256(project_id | type | normalized_value)`，天然幂等 upsert（跨任务/跨轮去重）。

| 实体 | normalized value | 关键属性（JSONB） | 产出能力 |
|---|---|---|---|
| Domain | punycode 小写注册域 | registrar、whois 摘要 | 用户输入 / SAN |
| Subdomain | punycode 小写 FQDN | 解析状态、cname 链、wildcard 标记、来源 source | subfinder/alterx/SAN |
| IP / CIDR | netip 规范文本 | version、asn、geo、cdn_ip | dnsx/naabu/mapcidr |
| Port | `ip:port/proto` | state、banner、confidence | naabu |
| Service | `ip:port:scheme` | title、status_code、server 头、favicon hash、jarm | httpx |
| URL | 规范化 URL | method、content_type、body hash | httpx/katana |
| Technology | name(+version) | 指纹来源 | httpx(wappalyzergo) |
| Certificate | sha256(PEM) | **CN、SAN[]、issuer、有效期、自签、指纹** | tlsx/httpx |
| ASN | AS{number} | org、country | Asn(Cymru) |
| CDN / WAF | type+name | severity | httpx(cdncheck) |
| Vulnerability | template-id@target | severity、tags、curl 复现、OOB 交互 | nuclei（二期） |
| Endpoint | 路径级 | method、参数、tag、来源（js/form/…） | katana（二期） |

### 6.2 关系（边表，方向统一 child → parent）

```
(Subdomain)─subdomain_of→(Domain)          (Subdomain)─cnames_to→(Subdomain)
(Subdomain)─resolves_to→(IP)
(Port)─────binds_on───→(IP)
(Service)──listens_on─→(Port)
(URL)──────served_by──→(Service | Subdomain)
(Endpoint)─belongs_to─→(URL)               (URL/Endpoint)─uses_tech→(Technology)
(URL)──────has_vuln───→(Vulnerability)
(Certificate)─issued_for→(Domain | Subdomain)   ← SAN 反哺入口
(IP/CIDR)──announced_by→(ASN)
(Service)──protected_by→(WAF | CDN)
```

### 6.3 反哺回路（图是循环的，不是树）

```
tlsx.Certificate.SAN[] ─新域名→ scope 校验 → 入库 Subdomain → 自动触发 subfinder/dnsx/httpx（≤N 轮）
dnsx 发现 IP 集合 → mapcidr.CoalesceCIDRs 聚合出网段画像（观察值聚合，非 BGP 宣告）→ scope 内 → naabu
[二期] ASN → BGP 前缀 → mapcidr → 新 CIDR → naabu（离线 MRT 数据，见 §5.3）
[二期] nuclei/interactsh → Vulnerability → has_vuln 边
```

收敛控制三件套：**迭代轮数预算**（recipe 参数，默认 3）+ **全局已见集合**（value-hash 去重）+ **scope 守卫**（project 声明允许的域名/CIDR 白名单，所有自动入队前强制校验，防止 Agent 无界扫描）。

### 6.4 存储模型（PostgreSQL）

```sql
project(id, name, scope_domains jsonb, scope_cidrs jsonb, config jsonb, created_at)
asset(id, project_id, type, value, value_hash, attrs jsonb, tags text[],
      source_task_id, first_seen, last_seen)            -- UNIQUE(project_id, type, value_hash)
edge(id, project_id, src_id, dst_id, relation, attrs jsonb, first_seen)
task(id, project_id, kind, params jsonb, status, progress, stats jsonb, error, created_at, started_at, finished_at)
job(id, task_id, capability, params jsonb, input_refs jsonb, status, attempt, error, timing…)
-- findings 不落独立大表：流式直接 upsert 进 asset/edge，按 source_task_id 回查任务结果
```

部分索引示例：`CREATE INDEX ON asset(project_id, type) WHERE type='subdomain'`；attrs JSONB GIN 索引按查询需要建。

## 7. Task / Job Engine

```
Task（用户可见：一次发现/扫描请求，REST/MCP 创建）
 └─ Job DAG（内部：一次 capability 调用，参数 + 输入资产引用）
     └─ Worker 池（per-capability，独立并发/限速配置）
```

- **状态机**：`pending → planning → running → cancelling → completed | cancelled | failed(partial_ok)`
- **短任务**（秒级，同步返回）：resolve_dns 单批、generate_subdomains、CIDR 计算、单次 ASN 查询、query/get_asset/get_task → REST 200 / MCP 直接返回
- **长任务**（异步）：discover_domain、scan_ports、probe_http、inspect_tls、crawl_web、run_vulnerability_scan、整条 recipe → REST 202+task_id / MCP 返回任务句柄 + `get_task` 轮询（可选 MCP progress notification）
- **Timeout**：job 级（per-capability 默认）+ task 级总预算
- **Cancellation**：context 贯穿 adapter（subfinder/naabu/katana/nuclei 原生支持；dnsx/tlsx 由 adapter 包装超时）
- **Retry**：仅瞬时错误（网络/限流）指数退避 ≤3；永久错误标记 job failed，**不阻断兄弟 job**（情报任务 best-effort 语义）
- **Partial Result**：finding 即 upsert；取消/超时保留全部已发现资产
- **Progress**：job 计数 + 事件总线 → SSE `GET /api/v1/tasks/{id}/events`；MCP 侧可选 notification
- **并发治理**：per-capability 池（naabu 1–2、dnsx/httpx 高、nuclei 中）+ 全局速率 + per-project 配额
- MVP 队列为进程内；接口按 `Queue` 抽象，二期换 Asynq（Redis）不改上层

## 8. Discovery Pipeline

**事件驱动 + recipe 模板**（非硬编码直线流程）：

```yaml
recipe: passive_recon        # MVP 主链路：安全（仅 DNS/HTTP 探测）
steps:
  - cap: subfinder   in: Domain            → Subdomain（流式）
  - cap: dnsx        in: Subdomain         → IP（含 wildcard 过滤）
  - cap: alterx      in: Subdomain(样本)   → 候选 → dnsx 验证
  - cap: httpx       in: [Subdomain,IP+Port] → URL/Service/Technology/CDN/WAF
  - cap: tlsx        in: URL:443           → Certificate(+Jarm/Ja3)
rules:                        # 反哺触发（新增资产 + in_scope 才入队）
  - Certificate.SAN 新增 → 重入 subfinder/dnsx/httpx（≤3 轮）
  - IP 聚合网段(mapcidr) in_scope → naabu（port_scan recipe 内）
---
recipe: port_scan            # 主动：naabu connect
  - cap: naabu       in: IP | CIDR         → Port
  - cap: httpx       in: Port              → Service
---
recipe: vuln_scan   # 二期：nuclei(+interactsh 可选)
recipe: web_crawl   # 二期：katana standard
```

- 每条 finding → 归一化 → upsert（去重）→ 若为**新增资产**且匹配 recipe 订阅类型 → scope 校验 → 自动入队下游 job
- recipe 版本化存 DB（`full_recon/passive_recon/port_scan/web_crawl/vuln_scan`），Agent 可整条调用也可单步调用

## 9. Web API / MCP 架构

**同一 service 层，两个薄壳**；工具语义 = 能力语义，不暴露 PD CLI 参数。

### 9.1 REST

| 端点 | 说明 |
|---|---|
| POST /api/v1/projects、GET /projects/{id} | 项目与 scope 管理 |
| POST /api/v1/tasks | 创建任务：`{recipe}` 或 `{capability, params}`（短任务同步返回结果） |
| GET /api/v1/tasks/{id}、DELETE /api/v1/tasks/{id} | 状态 / 取消 |
| GET /api/v1/tasks/{id}/events | SSE 实时进度 + 新发现 |
| GET /api/v1/tasks/{id}/results | 按 source_task_id 查任务产出资产 |
| GET /api/v1/assets?type=&q=&tag=&project_id= | 资产查询（分页/过滤） |
| GET /api/v1/assets/{id}、GET /assets/{id}/graph?depth=n | 详情 / 关系子图 |
| GET /api/v1/stats | 仪表盘统计 |

鉴权：MVP 静态 Bearer Token；RBAC 多租户后续。

### 9.2 MCP tools

| tool | 后端 service | 模式 | 阶段 |
|---|---|---|---|
| discover_domain | Discovery.Run(subfinder+alterx+dnsx 验证) | 长 | MVP |
| resolve_dns | Discovery.Run(dnsx) | 短 | MVP |
| generate_subdomains | Discovery.Run(alterx) | 短 | MVP |
| probe_http | Discovery.Run(httpx) | 短/长 | MVP |
| inspect_tls | Discovery.Run(tlsx) | 短/长 | MVP |
| scan_ports | Discovery.Run(naabu connect) | 长 | MVP |
| discover_asn | Discovery.Run(AsnAdapter Cymru) | 短 | MVP |
| query_assets / get_asset | Asset.Query / Get | 短 | MVP |
| get_task / cancel_task | Task.Get / Cancel | 短 | MVP |
| crawl_web | Discovery.Run(katana) | 长 | 二期 |
| run_vulnerability_scan | Discovery.Run(nuclei + OOB 可选) | 长 | 二期 |

安全控制（scope 守卫、限速、安全模式=仅被动能力、审计）统一在 service 层，REST 与 MCP 行为完全一致。

## 10. 项目目录结构

```
xlens/
├── cmd/xlens/main.go           # 单二进制：REST + MCP + worker（wire 注入）
│                               #   子命令：serve / migrate / discover(冒烟)
├── internal/
│   ├── capability/             # ports：能力接口 + XLens 自有 DTO（零 PD 依赖）
│   ├── adapter/                # 防腐层，PD 类型不出此层
│   │   ├── subfinder/ dnsx/ httpx/ tlsx/ alterx/ naabu/
│   │   ├── mapcidr/            # CIDRTool 实现（纯函数）
│   │   ├── params/             # job params 解码工具
│   │   ├── asn/                # 自实现：Cymru DNS WHOIS
│   │   ├── nuclei/             # 二期：lib/nuclei SDK
│   │   └── interactsh/         # 二期：可选，默认关闭
│   ├── core/
│   │   ├── asset/              # 模型、归一化、upsert、scope 守卫、Graph 摄取
│   │   ├── task/               # Task/Job 引擎、worker 池
│   │   ├── pipeline/           # recipe、触发规则（M3）
│   │   └── event/              # 事件总线
│   ├── service/                # 应用服务（REST/MCP 共用，M4）
│   ├── api/                    # REST（Gin，M4）
│   ├── mcp/                    # MCP（go-sdk，M4）
│   ├── storage/                # Postgres repos + goose 迁移 + mem 测试实现
│   └── config/
├── migrations/                 # （由 internal/storage/migrations 内嵌取代）
├── deploy/                     # docker-compose 等
├── tools/tmpl-sync/            # nuclei-templates 数据同步器（pin + checksum）
├── web/                        # 前端（后期）
└── docs/                       # 设计 + 实施计划 + ADR
```

单 Go module 起步，边界稳定后可拆 `xlens-core` 供第三方嵌入。

## 11. MVP 范围（第一阶段）

**包含**：
- Project 管理 + scope 白名单
- Asset/Edge 模型（Domain/Subdomain/IP/CIDR/Port/Service/URL/Technology/Certificate/ASN/CDN/WAF）
- Task/Job 引擎（异步、进度、取消、重试、部分结果、per-capability 并发）
- `passive_recon` recipe（subfinder→dnsx→httpx→tlsx + SAN 反哺）+ `port_scan` recipe（naabu connect）
- Adapter 8 个：**subfinder、dnsx、httpx、tlsx、alterx、mapcidr(transform)、naabu(connect)、asn(Cymru 自实现)**
- REST 全量 + SSE + MCP 12 个 tools
- Postgres 单机、静态 Token、docker-compose 单容器编排

**不含（二期）**：nuclei + 模板管理、interactsh（可选开关）、katana、naabu SYN 特权、WS（SSE 足够）、分布式 worker、前端、RBAC。

## 12. 决策记录（已确认）

| # | 决策 | 状态 |
|---|---|---|
| D1 | 存储 PostgreSQL 单选 | ✅ |
| D2 | MVP adapter 集合（§11） | ✅ |
| D3 | naabu MVP 用 connect 模式；SYN 后续特权容器 | ✅ |
| D4 | **asn.projectdiscovery.io 外部服务否决 → 不引入 asnmap 库；ASN 由 AsnAdapter（Cymru DNS WHOIS）自实现；BGP 网段扩张二期离线数据** | ✅ |
| D5 | **interactsh 为可选组件，xlens.yaml `oob` 节配置；enabled=false 或 server_url 未配置即不启用**（已实现：OOB 会话管理 + REST + MCP 工具，仅在启用时挂载）；nuclei 以 NoInteractsh 运行（oast 类模板降级非报错）；自托管 server 仅在开启时部署 | ✅ |
| D6 | nuclei 引擎经 `lib/nuclei` SDK 接入（二期），模板作数据依赖（pin + checksum） | ✅ |
| D7 | katana 锁 commit（dev 版 API 变更） | ✅ |
| D8 | subfinder provider API keys 由 XLens 统一 secrets 管理（配置文件路径注入） | ✅ |
| D9 | 前端 Vue 3 + TS + Vite + Naive UI（后期实施） | ✅ |

## 13. 风险与缓解

| 风险 | 缓解 |
|---|---|
| PD 共享库小版本漂移（utils/gologger/retryabledns 版本差） | Go MVS 取高版本；M1/M2 里程碑设全能力冒烟关卡 |
| katana-dev API 与已发布版不兼容 | go.mod pseudo-version 锁 commit；升级走专门 PR + 合同测试 |
| nuclei 依赖树庞大、构建变重 | 二期才引入；Dockerfile 分层缓存；模板目录独立卷 |
| nuclei XDG 目录副作用（import 即建 ~/.config/nuclei） | 启动时设 `NUCLEI_CONFIG_DIR` 指向 XLens 数据目录 |
| nuclei headless 模板可触发 Chrome 自动下载 | SDK 默认禁用 headless；开启需显式配置 `UseInstalledChrome`，容器内无浏览器时直接报错而非下载 |
| Cymru DNS WHOIS 有速率要求 | 去重 + 长 TTL 缓存 + ≤60qpm 限速 + 退避；大批量 IP 场景二期评估 MRT 离线导入 |
| naabu SYN 特权（root/CAP_NET_RAW + libpcap cgo） | MVP 仅 connect；SYN 走二期特权 worker profile |
| subfinder 半数被动源需 API key | D8：provider-config 路径注入 + 无 key 降级（仅 NoKey 源） |
| gologger 全局 stdout 噪音 | adapter 初始化统一 silent / 重定向 slog |
| Agent 无界扫描 / 越界目标 | scope 守卫在 service 层强制 + 任务参数白名单校验 + 审计日志 |

## 14. 后续扩展方向

1. 分布式 worker（Asynq + Redis）与多节点扫描
2. ASN→BGP 前缀扩张（离线 RouteViews/RIPE RIS 数据自托管）
3. nuclei 模板管理 UI / 自定义模板 / 模板签名校验
4. 截图、favicon 情报、被动指纹增强
5. 变更监控（定时重扫 + 差异告警：webhook/Slack/Telegram）
6. 图数据库 / 攻击面图谱可视化（前端 G6）
7. RBAC、多租户、审计
8. gRPC 插件系统（接入非 PD 能力，如 masscan/fscan 等）
9. MCP resources / prompts（recon playbook 供 Agent 编排）
10. pgvector 语义检索（资产情报问答）
