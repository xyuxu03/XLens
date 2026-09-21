# XLens 总体架构设计

| | |
|---|---|
| 状态 | 已评审通过（含 P0 修订，决策记录见 `adr/0003`–`0005`） |
| 日期 | 2026-09-20 |
| 核心原则 | **XLens 是可控、可批量、可编排、可查询、可持续运行的 Scanner Platform；ProjectDiscovery 只是底层扫描引擎** |

---

## 1. 定位与目标

XLens = **Scanner Platform + Asset Intelligence Platform + Agent Interface**。

定位：

- **Scanner Core 是一等公民**：Scan / TargetSet / Policy / Pipeline / Scheduler / Queue / Worker / Rate 构成完整扫描平台，PD 仅经 Adapter 提供执行能力。
- **批量是一等公民**：任何入口（单目标、列表、文件、ASN、IP Range）最终归一为一个 `Scan{target_set, policy, stages}`。
- **可控性优先于自动闭环**：限速、并发、预算、暂停/恢复是显式的一等能力；自动反哺（SAN 回路等）是可开关的反馈机制，受预算与轮数约束。
- **可持续运行**：Observation 时间线模型支持重扫 diff、资产变化、出现/消失检测。

非目标（本阶段）：多租户、分布式调度（架构预留 Worker 拆分，MVP 单进程）、漏洞利用。

## 2. 设计原则

1. **控制面与执行面解耦**：Control Plane（REST/MCP/Service/Scheduler）与 Worker Plane（WorkerPool/Rate/Adapter）接口分离；MVP 同进程运行，未来可拆多 Worker。
2. **状态必须可恢复**：SQLite 兼作任务状态存储与持久化 Job Queue（lease + heartbeat + reaper，ADR 0007），进程重启不丢在途任务。
3. **强类型契约，拒绝隐式 DSL**：Stage 之间用显式 Input/Output 契约 + Converter 连接，不用 `Where/Filter/Tags` 拼查询（ADR 0004）。
4. **展开必须预估**：ASN/CIDR/IP Range 等可展开目标在 planner 阶段先做 Expansion Estimate，超预算需显式确认（ADR 0004）。
5. **PD 参数不外泄**：API/Policy 只表达 XLens 语义；Adapter 负责翻译成 PD 选项。core/capability 保持零 PD 依赖（depguard 强制）。
6. **Observation 与 Asset 分离**：资产存 latest 状态，扫描历史存 append-only Observation（ADR 0005）。

## 3. 总体架构

```
                            XLens（单二进制 MVP）
        ┌────────────────────────────┴────────────────────────────┐
        │                                                         │
   CONTROL PLANE                                             WORKER PLANE
        │                                                         │
  ┌─────┴──────┐                                           ┌──────┴───────┐
  │ Web / REST │                                           │ WorkerPool   │
  │ MCP        │                                           │（MVP 同进程） │
  └─────┬──────┘                                           └──────┬───────┘
        │                                                         │
  ┌─────┴────────────────┐                                        │
  │ ScanService          │  create/pause/resume/cancel/append     │
  │ QueryService         │  list/search                           │
  │ ProfileService       │  domain/ip/cidr/webapp/service profile │
  └─────┬────────────────┘                                        │
        │                                                         │
  ┌─────┴─────────────────────────────────────┐                  │
  │ Planner                                   │  TargetSet 解析/  │
  │  · 目标归一/去重/分类/展开                  │  展开预估/确认    │
  │  · Pipeline 模板 → Scan 的 Stage DAG 物化   │                  │
  └─────┬─────────────────────────────────────┘                  │
        │                                                         │
  ┌─────┴─────────────────────────────────────┐                  │
  │ Scheduler（Scan 状态机）                    │                  │
  │  · Stage 依赖解析 / 输入评估 / 批量切片入队  │                  │
  │  · 反馈轮次与预算 / reaper（租约回收）       │                  │
  └─────┬─────────────────────────────────────┘                  │
        │                                                         │
  ┌─────┴─────────────────────────────────────┐                  │
   │ Job Queue（SQLite）                        │◀─────────────────┘
   │  BEGIN IMMEDIATE · lease · heartbeat       │   lease 领取
  └─────┬─────────────────────────────────────┘
        │
  ┌─────▼─────────────────────────────────────┐
  │ Rate Controller（层级令牌桶）               │
  │  global → scan → target-group → host       │
  └─────┬─────────────────────────────────────┘
        ▼
  ┌─────────────────────────────────────────────┐
  │ Capability Engine → PD Adapter → PD Tools    │
  └─────┬───────────────────────────────────────┘
        ▼
  ┌─────────────────────────────────────────────┐
  │ Finding Merger → Asset Store + Observation   │
  │ （统一评估：含 relation target，见 §10.2）     │
  └─────────────────────────────────────────────┘
```

关键数据流：**Scheduler 不由 finding 事件逐资产驱动，而是主动评估"哪些目标/资产该进入这个 Stage"，按批切片入队**。Finding 只负责写资产与 Observation，并可节流地唤醒 Scheduler 做一次 Stage 重评估（反馈）。

## 4. Scanner Core 包结构

```
internal/
  scanner/
    target/      TargetSet 解析/归一/去重/展开（domain|sub|ip|range|cidr|asn|url|batch|file）
    policy/      ScanPolicy 四拆模型、preset、合并解析、快照
    pipeline/    Pipeline 模板、Stage/契约注册、Converter 注册
    planner/     target_set + policy + pipeline → Stage DAG 物化 + 展开预估
    scheduler/   Scan/Stage 状态机、依赖调度、分片入队、反馈重评估、reaper
    queue/       SQLite Job Queue（enqueue/lease/heartbeat/complete/fail/requeue）
    worker/      WorkerPool、执行、ctx 取消传播、进度上报
    rate/        层级令牌桶（global/scan/group/host）、跨 scan 共享、TTL 淘汰
  capability/    能力接口 + DTO，零 PD 依赖
  adapter/       PD 适配器 + Executor + policy→options 映射
  core/asset/    资产模型/归一化/图/scope
  core/event/    事件总线
  storage/       SQLite repos + migrations + mem 实现（测试用）
  service/       ScanService / QueryService / ProfileService
  api/           REST + SSE
  mcp/           工具集
```

## 5. 核心模型

### 5.1 Scan

```go
type Scan struct {
    ID         string
    ProjectID  string
    TargetSetID string
    Policy     PolicySnapshot  // 解析后的四拆快照，保证可复现
    Stages     []StageInstance // 可变 DAG：Pipeline 模板物化而来，运行中可追加（§5.4）
    Status     ScanStatus      // pending|running|pausing|paused|cancelling|completed|failed|cancelled
    Progress   ScanProgress
    CreatedAt, StartedAt, FinishedAt time.Time
}
```

Scan 生命周期除 create/pause/resume/cancel 外，还有两个语义不同、不可混用的操作：

- **`retry_scan`**：只把该 Scan 内 `failed|dead` 的 Job 重新置回 `queued`（`attempt=0`），并重开对应 Stage；**不新建 Scan**，scan_id / 进度 / 事件流保持连续。适合失败重投、修复后重跑。
- **`rescan`**：以同一 `TargetSet`（或从资产库按查询重新生成的 TargetSet）**新建一个 Scan**，用于时间点对比。"过去一个月新增了哪些资产"依赖新旧 Scan 的 Observation diff，因此必须是新 Scan，不能复用 scan_id。

### 5.2 TargetSet / Target

```go
type TargetType string // domain|subdomain|ip|ip_range|cidr|asn|url

type TargetSet struct {
    ID, ProjectID, Name, Origin string  // origin: inline|file|asset_query
    Count  int
    ByType map[TargetType]int
}
type Target struct {
    ID, TargetSetID string
    Seq   int          // 稳定序号，分页游标
    Type  TargetType
    Value string       // 归一化
    State string       // pending|expanded|done|skipped
    ExpandedFrom string // 展开来源（如 ASN→prefix 的父目标）
}
```

支持输入：单值、列表、文件（`domains.txt` 流式解析）、`AS12345`、`1.1.1.1-1.1.1.254`、CIDR。ASN/IP Range/CIDR 的展开在 planner 阶段落 `target` 表，不进内存。

### 5.3 ScanPolicy（四拆，ADR 0005）

```go
type ScanPolicy struct {
    Name       string                        // stealth|normal|aggressive|custom
    Execution  map[string]ExecutionPolicy    // per capability
    Capability map[string]CapabilityOptions  // per capability，强类型 schema 由能力拥有
    Target     TargetPolicy
    Pipeline   PipelineOptions
}

type ExecutionPolicy struct {                  // 只含调度/速度语义
    Concurrency int           // 同能力并行 job 数（worker 槽位）
    QPS         float64
    PPS         int           // 端口扫描专用
    Timeout     time.Duration // 单 job 超时
    Retry       int
    BatchSize   int
    Delay       time.Duration // job 间最小间隔（stealth）
}

type TargetPolicy struct {
    ScopeEnforcement string   // strict（丢弃域外 finding）| detect（打标留存）
    MaxTargets       int
    ExpansionBudget  ExpansionBudget // 见 §8.7
    Include, Exclude []string        // 目标级包含/排除
}

type PipelineOptions struct {
    FeedbackMaxRounds int
    FeedbackBudget    int   // Stage 级预算
    PauseMode         string // drain|graceful 默认
}
```

`CapabilityOptions` 举例（由能力注册表定义并校验，不映射 PD CLI）：
`dns{resolvers,types,drop_wildcard}`、`port{ports,top_ports,mode}`、`http{tech_detect,follow_redirect,headers,proxy}`、`crawl{depth,rate}`、`vuln{tags,severities,template_dirs}`。

解析顺序：`preset → pipeline 默认 → 请求覆盖`，结果存 `PolicySnapshot` 于 Scan。

### 5.4 Pipeline / Stage（强类型契约，ADR 0004）

```go
type Pipeline struct {       // 模板：仅决定 Scan 初始 Stage 集合
    Name   string
    Stages []StageTemplate
}

type StageTemplate struct {
    Name       string
    Capability string
    Inputs     []InputEdge    // 强类型输入边（见下）
    Batch      int
    DependsOn  []string
    Optional   bool
    Feedback   *FeedbackPolicy // {Enabled, MaxRounds, Budget}
}

// 能力自声明契约
type Contract struct {
    Input  InputKind      // "resolve_names"|"probe_targets"|"port_targets"|"tls_hosts"|"crawl_root"|...
    Output []asset.Type
}

// Stage 边 = 显式 Converter（注册、可单测），不是 Where 查询
type InputEdge struct {
    From    string          // "target_set" 或上游 Stage 名
    Convert ConverterRef    // 如 PortRecord→ProbeTarget（含 scheme 启发）
}
```

关键约定：
- Stage 输入来源只有两种：**TargetSet 切片**或**上游 Stage 产出的强类型记录**（经 Converter）。资产库是其中一种 Provider（重扫时从资产表分页读取），但绝不出现自由谓词。
- 例：`port→http` 的 Converter：`PortRecord{ip,port,proto} → []ProbeTarget`（80/8080→http、443/8443→https、其余 http+https 双试）。
- **Scan 的 Stage DAG 可变**：Pipeline 只是初始模板；运行中可 `append stage`（依赖必须可满足），追加记入审计，每个 StageInstance 携带独立 policy 快照（P1-6）。

内置 Pipeline 模板：

| pipeline | stages |
|---|---|
| `dns` | dnsx(targets) |
| `port_scan` | naabu(targets) |
| `service_scan` | naabu → http(port→probe) → tls(url→tls_hosts) |
| `discovery` | subfinder → dnsx(sub→names) → asn(ip→ips) |
| `web_discovery` | http(targets) → tls(url) → katana(url, optional) |
| `api_discovery` | katana → api-extract(endpoint) |
| `full_recon` | subfinder → dnsx → naabu → http → tls → katana → api-extract |
| `vulnerability_scan` | nuclei(url/ip 资产) |

Pipeline 只是"初始 Stage 模板"，因此它同时承担**单能力执行**：`dns`/`port_scan`/`web_discovery`/`vulnerability_scan` 各自物化 1 个 Stage，就是"只做 DNS / 只扫端口 / 只做 HTTP / 只跑 Nuclei"。所有入口（REST/MCP/Web/CLI）的单能力调用都经 planner 物化为**单 Stage Scan**，再叠加一个可选的同步便利层（内部仍是 create_scan + 轮询，不新增执行路径）。由此保证限速、队列、scope、事件流在单能力与全量扫描下行为一致，不存在绕过路径。

### 5.5 Task / StageInstance / Job

- **StageInstance（对外可称 task/stage）**：Scan 内某 Stage 的一次执行，承载进度/计数/反馈轮次/预算消耗。
- **Job**：执行单元，**强类型批量输入**：

```go
type Job struct {
    ID, ScanID, StageID string
    Capability string
    InputKind  string          // 与 Contract.Input 对应
    Inputs     json.RawMessage // []ProbeTarget / []ResolveName / []PortTarget ...
    Status     JobStatus       // queued|leased|running|done|failed|cancelled|dead
    Attempt, MaxAttempts int
    LeaseOwner string
    LeaseExpiresAt, HeartbeatAt *time.Time
    Error string
    CreatedAt, StartedAt, FinishedAt time.Time
}
```

Job 去重键 `hash(stage_id, canonical(inputs))`，重启/重试幂等。Executor 在 adapter 边界把强类型 Inputs 翻译回 PD 原生形态（naabu 收 `ip/cidr` 字符串、tlsx 收 `host:port`、httpx 收 url/host）——**内部强类型，外部不强行抽象 PD 原生参数**。

## 6. 批量扫描设计

```
TargetSet(10000 domains)
  → planner：归一/去重/分类/展开（落 target 表）
  → Scheduler：Stage 就绪 → 取输入（target 切片或资产分页）→ 按 batch_size 切片
  → Job(batch=100) × 100 → WorkerPool 并发消费（受 ExecutionPolicy.concurrency 限）
  → Finding Merger → 资产/Observation → 下一 Stage
```

- **一个 Scan、一个 Scheduler、N 个 Job**，不是 N 个 Scan。
- **扇入**：Stage 完成 = 其全部 Job 终态；Scheduler 聚合计数后解锁下游。
- **幂等**：去重键保证重启不重复建 Job；done chunk 跳过。
- **Job 粒度显式受控**（ADR 0005 §粒度）：`min_batch` / `max_jobs_per_stage` 防止无限细化；port_scan 的 Job 单位是整个 CIDR shard（≤65536 地址），不是单端口。
- 目标读取走 `target(scan_id, seq)` 游标分页，避免全量载入内存。

## 7. Rate Limit / Concurrency 设计（ADR 0005）

两级限流职责分明：

- **inter-job（槽位）**：`ExecutionPolicy.concurrency` = 该能力并行 Job 数，WorkerPool 按能力占槽。
- **intra-job（适配器内部）**：Adapter 把 ExecutionPolicy 翻译成 PD 内部参数（dnsx Concurrency / httpx Threads / naabu Rate）。两者相乘关系由 `OptionsFromPolicy` 约束，避免"4 并发 × 50 线程"失控。

速率控制 = **层级令牌桶，跨 Scan 共享**：

```
global → scan → target-group（/24 或根域）→ host
```

一次发包须逐层取 token。策略字段：`global{pps,qps}`、`per_scan{}`、`per_group{granularity,rate}`、`per_host{rate}`。

**并发优先级**：`config.engine.capabilities[c].concurrency` = 平台级该能力 worker 槽位上限（**跨 Scan 共享**，保证重叠扫描不超额）；`ScanPolicy.Execution[c].Concurrency` = 单 Scan 内该能力的并行 Job 上限；实际并行度 = `min(平台剩余槽位, scan policy)`。速率同时受全局上限（config）、scan、group、host 四层约束。

难点与对策：**host 维度基数可能百万级** → 分片 map + TTL/LRU 淘汰（不活跃的 host 桶回收）；group 桶同理。Limiter 是无状态接口 + 进程内实现；未来拆 Worker 时可换 Redis 实现而不改契约。

**实现选型**：底层直接采用 ProjectDiscovery `ratelimit` 库——`global`/`scan` 用 `Limiter`（整段 refill，比 `x/time/rate` 更贴合扫描器节奏），`group`/`host` 用 `MultiLimiter`（per-key 桶，`Remove(key)` 即淘汰），`AutoLimiter` 预留给未来的自适应降速。PD 工具自身也用该库，语义经过验证，避免手写分片桶的淘汰竞态。

## 8. 五类目标扫描流程

统一形态：`target 解析/展开 → Stage DAG → 资产 + Observation`。

### 8.1 Domain
```
domain → subfinder → subdomain → dnsx → ip
       → http → url/service/tech/cdn → tls → certificate
feedback(可选)：certificate.SAN → dnsx（MaxRounds=2，Budget=stage 级）
```

### 8.2 Subdomain
```
subdomain → dnsx → ip → http → url/service → tls → cert
```

### 8.3 IP
```
ip → asn → asn(prefixes)
   → naabu → port → http(经 Converter：仅 http 启发端口) → service/url → tls(TLS 端口) → cert
```
`port→http`/`ip→asn` 的接力由 Stage 契约驱动（§5.4）；relation target 统一经 Finding Merger 评估（§10.2）。

### 8.4 IP Range
```
1.1.1.1-1.1.1.254 → mapcidr 展开为 CIDR 列表 → 同 8.5
```

### 8.5 CIDR
```
CIDR → 分片（≤65536 地址/shard）→ naabu → port → http → service/url → tls → cert
```
所有入口（REST/MCP/Web/CLI）统一经 planner 分片，逻辑只有一份。

### 8.6 ASN
```
AS12345 → ASN 前缀解析 → ExpansionEstimate → （确认后）CIDR 列表 → 分片 → naabu → …
```

### 8.7 展开预估与两阶段确认（ADR 0004）

可展开目标（asn/cidr/ip_range）在 planner 阶段**先估不扫**：

```go
type ExpansionEstimate struct {
    Targets, Addresses, Prefixes int
    EstDuration                  time.Duration // 按 policy 速率推算
    Exceeds                      bool
    Reason                       string
}
```

`create_scan` 行为：`Exceeds && !confirm` → **不建 Scan**，返回 estimate + `requires_confirmation`；调用方显式 `confirm=true` 或收窄范围/降低预算后重提。预算维度：max_targets、max_addresses、max_prefixes。这是安全/法律约束，不只是性能约束。

### 8.8 URL
```
url → http → url/service → tls → cert → katana → endpoint → api-extract → api
```

## 9. Web/API/Endpoint Discovery（ADR 0004）

`api-detect` 不做单点启发式，改为**提取器注册表**，输出统一 `EndpointCandidate{Source, Confidence}`，合并去重后落 endpoint/api：

| 提取器 | 来源 | 置信度 |
|---|---|---|
| OpenAPIExtractor | 抓取并解析 `openapi.json`/`swagger.json`/`/docs`/`/redoc` | authoritative（含 method/params） |
| GraphQLIntrospector | introspection 查询（policy 门控，默认关） | authoritative |
| KatanaExtractor | 爬取 URL/表单/JS 引用 | candidate |
| JSStaticExtractor | JS 静态提取 fetch/axios/XHR/`__NEXT_DATA__`/sourcemap | candidate |
| HTMLFormExtractor | form action/method/inputs | candidate |
| ResponseExtractor | 响应内容特征（json 等） | weak |

诚实边界：**"全量 API"是目标不是保证**；只有可达的 spec 是权威来源，其余为候选并标注置信度。

Endpoint 模型（独立表）：

```go
type Endpoint struct {
    ID, ProjectID string
    Method, URL   string
    Params        []Param // {name, in: query|path|body, type?}
    ContentType   string
    StatusCode    int
    Source        string // openapi|graphql|katana|js|form|response
    Confidence    string // authoritative|candidate|weak
    FirstSeen, LastSeen time.Time
}
```

查询：`list_urls / list_endpoints / get_endpoint / list_apis / get_webapp_apis`。

## 10. Asset Model + Observation + Profile Query（ADR 0005）

### 10.1 资产模型
15 类资产 + 12 关系 + 归一化 + scope + 反向边。资产带 `scan_id` 来源；Endpoint 独立成表（§9）。

**WebApp 是物化资产类型**（`asset.TypeWebApp`），`value = canonical origin`（`scheme://host[:port]`，去 path/query/fragment）。Finding Merger 在观察到 URL/service 时 upsert 对应 WebApp，聚合 title/tech/cdn/waf/status/cert，并与 url、endpoint 建边（`belongs_to`）。这样 `get_webapp_profile` 有稳定主键，可承载 `first_seen/last_seen` 与"归属哪个 Scan"，而不是每次查询临时聚合 url/service 投影。

### 10.2 Finding Merger 统一评估
**所有 finding（含 relation target）都经 Finding Merger**：归一 → upsert 资产 → 写 Observation → （节流）唤醒 Scheduler 重评估相关 Stage。编排入口唯一。

**Result→Finding Reducer**：adapter 产出的是 `capability.*Result`（如 `ProbeResult`/`PortResult`），而 Merger 只认 `asset.Finding`。每个能力注册一个 **Reducer**（`capability.*Result → asset.Finding + []FindingRelation`），负责：资产类型/值/属性映射、关系声明（含 `Reversed` 反向边）、以及 Observation 的 `state` 映射（open/closed/alive/dead/new/gone/present）。Reducer 与 Converter 一样注册、可单测，是能力接入的第三个强类型接缝（Contract / Converter / Reducer）。

### 10.3 Observation（扫描历史，append-only）

```go
type Observation struct {
    ScanID, StageID, Capability string
    Subject  asset.Ref          // ip/port/url/service/...
    State    string             // open|closed|alive|dead|new|gone
    Attrs    map[string]any
    ObservedAt time.Time
}
```

- 资产表存 latest；Observation 存时间线 → 支撑重扫 diff、端口/服务变化、资产出现/消失、置信度衰减。
- **粒度控制**：每 (scan, stage, subject) 至多一条，避免包级爆炸。
- **幂等**：租约重投导致 Job 可能重跑 → Observation 以 `(scan,stage,subject,state,time_bucket)` 去重。
- **保留策略**：按项目配置 retention（如 90 天/每资产最近 N 条），防止存储爆胀。

### 10.4 Profile Query（service 层聚合，不新建存储引擎）

```
get_domain_profile(root)    → subdomains/ips/ports/services/urls/technologies/
                              certificates/endpoints/apis/vulns/discovery_history
get_ip_profile(ip)          → asn/ports/services/urls/ptr/vulns
get_cidr_profile(cidr)      → live_hosts/ports_summary/services_summary
get_webapp_profile(url)     → service/tech/cert/endpoints/apis/vulns
get_service_profile(ip:port)→ scheme/title/tech/cert/urls/vulns
```

统一分页/limit，支持 `since/until`（基于 Observation）。

## 11. MCP 能力设计

原则：**MCP = service 薄封装，与 REST 完全同权；Agent 可全流程自闭环（含建项目）**。

```
项目:   create_project, list_projects, get_project
扫描:   create_scan, get_scan, list_scans, cancel_scan, pause_scan, resume_scan,
        append_stage, get_scan_results, get_scan_events, estimate_scan
便捷:   scan_domain, scan_subdomain, scan_ip, scan_cidr, scan_ip_range,
        scan_asn, scan_url, scan_batch
单能力: run_dns, scan_ports, probe_http, inspect_tls, crawl_web, run_nuclei
查询:   list_assets, search_assets, get_asset, get_asset_graph,
        list_urls, list_endpoints, get_endpoint, list_apis, get_webapp_apis
画像:   get_domain_profile, get_ip_profile, get_cidr_profile,
        get_webapp_profile, get_service_profile
元信息: list_capabilities, list_pipelines, list_policies
OOB:    oob_new_session, oob_get_interactions
```

- `scan_*` 统一语义：`create_scan(target/policy/pipeline) → handle`；`estimate_scan` 先行（§8.7）。
- 长任务：返回 handle；`get_scan` 轮询；`get_scan_events(since_seq)` 增量取事件。
- 所有 `scan_*` 与单能力工具都走同一 planner/scheduler，**无绕过路径**。

## 12. ProjectDiscovery Adapter 设计

保留分层与 depguard（ADR 0001），增强四点：

1. **Policy→Options 映射**：`scanner/exec.OptionsFromPolicy` 把 `ExecutionPolicy + CapabilityOptions` 翻译成 **capability query DTO**（PD-free）；adapter 再把 query DTO 转成 PD 原生 Options。PD 参数不出 adapter 边界，且映射本身可在 scanner 层单测。
2. **执行契约统一**：`scanner/exec` 提供 `model.Executor` 桥——强类型 `job.Inputs` 解码 → 调用 capability（PD-free 接口）→ `scanner/reduce` 归约 → `emit(asset.Finding)`。adapter 只实现 capability 接口，不接触 Job 模型。
3. **资源复用**：同能力 runner/client 池化（避免每 job 重建 dnsx client、nuclei 全量模板加载的开销）。
4. **能力补齐**：`ASNPrefixResolver`（ASN→全量前缀，供 §8.6）；`api-extract` 提取器（纯 Go，非 PD）。

`capability` 包与 core 继续零 PD 类型泄漏。

### 12.1 PD 引擎清单（13 个参考项目 → XLens 能力）

| PD 项目 | XLens 能力 | 依赖形态 | 里程碑 |
|---|---|---|---|
| subfinder | `subdomain`（被动枚举） | Go 库 | M1–M3 |
| dnsx | `resolve`（DNS/CDN/泛解析） | Go 库 | M1–M3 |
| alterx | `generate`（排列生成） | Go 库 | M1–M3 |
| httpx | `http_probe` | Go 库 | M3 |
| tlsx | `tls_inspect` | Go 库 | M3 |
| naabu | `port_scan` | Go 库 | M2–M3 |
| katana | `crawl` | Go 库 | M3 |
| nuclei + nuclei-templates | `vuln_scan` |  Go 库 + `tools/respack` | M3 |
| interactsh | `oob` | Go 库 | M3 |
| mapcidr / ASN(Cymru 自实现) | `cidr` / `asn` | Go 库 | M1 |
| **ratelimit** | `rate.Controller` 实现底座（非扫描能力） | Go 库 | **M2** |
| **shuffledns** | `subdomain_bruteforce`（字典爆破） | 原生优先 + 可选 massdns 加速 | **Phase 2** |
| **proxify** | `traffic_capture`（流量捕获/上游代理） | Go 库嵌入（MITM 监听） | **Phase 2** |

**外部依赖约束**（与"单二进制 + SQLite"形态的张力，全部标为可选/门控）：
- `shuffledns` 的 massdns 加速路径需要外部 `massdns` 二进制（`adapters.shuffledns.massdns_path` 存在且显式启用才加载）；默认走原生 `wordlist × target → dnsx 解析 + 泛解析过滤`，保持单二进制。
- `proxify` 的 MITM 需要安装根证书，且流量须"流经"代理（无头浏览器 / 配上游的 katana / 手工浏览）；作为 Phase 2 独立能力，不进 MVP。
- ~~vulnx~~（漏洞情报）经评审**不纳入**：与 nuclei 扫描定位重叠，且引入 PD cloud API key 依赖。

## 13. Web UI 信息架构

Vue 3 + TS + Vite + Naive UI；REST + SSE。

```
Dashboard       总览：scan 数/资产数/运行中/实时速率
Projects        项目与 scope
Targets         TargetSet 管理（文件上传、展开预览、estimate 预览）
Scan Profiles   Policy 管理（preset + custom）
Pipelines       内置/自定义 pipeline 查看
Scans           列表（状态/进度/目标数/发现数/耗时）
  └ 详情        目标、Policy 快照、实时速度、实时进度、当前 Stage、
                成功/失败数、发现资产数、队列深度、并发占用、耗时、事件日志(SSE)
Assets          Domains/IPs/Ports/Services/WebApps/Endpoints/APIs/
                Certificates/Technologies/Findings
Scan History    历史与 diff（基于 Observation 的出现/消失/变化）
```

## 14. 数据库模型

```sql
project(id, name, scope_domains[], scope_cidrs[], egress_policy jsonb, created_at)

target_set(id, project_id, name, origin, count, by_type jsonb, created_at)
target(id, target_set_id, seq, type, value, state, expanded_from)
  -- INDEX (target_set_id, seq)

scan_policy(id, project_id, name, preset, spec jsonb, created_at)
scan(id, project_id, target_set_id, policy_snapshot jsonb,
     status, progress jsonb, stats jsonb, created_at, started_at, finished_at)
scan_stage(id, scan_id, name, capability, status, round,
           total_jobs, done_jobs, failed_jobs, findings, budget_used,
           policy_snapshot jsonb, started_at, finished_at)

job(id, scan_id, stage_id, capability, input_kind, inputs jsonb,
    status, attempt, max_attempts, error,
    lease_owner, lease_expires_at, heartbeat_at,
    created_at, started_at, finished_at)
  -- INDEX (status, capability, created_at) WHERE status IN ('queued','leased')

asset(..., scan_id)
edge(...)
endpoint(id, project_id, method, url, params jsonb, content_type,
         status_code, source, confidence, first_seen, last_seen)
observation(id, scan_id, stage_id, capability, subject_type, subject_value,
            state, attrs jsonb, observed_at)
  -- UNIQUE (scan_id, stage_id, subject_type, subject_value, state, time_bucket)
scan_event(id, scan_id, seq, type, payload jsonb, created_at)  -- SSE 回放
stage_output(seq, stage_id, scan_id, record jsonb, created_at) -- 上游强类型记录
stage_cursor(stage_id, source, last_seq)                       -- 物化游标（target seq / output seq，1-based）
```

队列语义：worker 在 `BEGIN IMMEDIATE` 事务内领取最旧 pending job 并置 `leased` + `lease_expires_at`（SQLite 单写者模型，无双租，语义等价 `FOR UPDATE SKIP LOCKED`，ADR 0007）；运行中周期续租（`heartbeat_at`）；reaper 回收过期租约（`attempt++`，超限置 `dead`）。**领取只服务 `pending|running` 状态的 scan**（SQLite 事务内选取 / mem 同语义）——这是 pause_drain 的存储级根基。满足：重启可恢复、worker 崩溃恢复、partial result、pause/resume。

## 15. 安全边界

1. **Scope 强制在两个层面**：API 入口校验 + **Job 物化时强制**（planner/scheduler 对展开与反馈产物再过滤）。
2. **Scope 留存策略**：`TargetPolicy.scope_enforcement = strict|detect`；strict 丢弃域外 finding，detect 打标留存（可见但不触发后续）。
3. **Egress 策略（项目级）**：禁扫内网/云元数据（169.254.169.254 等）、代理出口配置；nuclei `RestrictLocalNetwork` 只是局部，平台层统一兜底。
4. **展开预算确认**（§8.7）：安全/法律约束。
5. **认证**：账号系统（首启注册 → system_admin，三角色 system_admin/admin/viewer；JWT access+refresh；viewer 只读、用户管理仅 system_admin，ADR 0007 §6）+ 可选静态 Bearer token（master/Agent 凭据）；`/mcp` 同走中间件；MCP stdio 本地免鉴权。
6. depguard 分层规则保留。

## 16. MVP 范围

**Phase A — Scanner Core（最高优先）**
- Target/TargetSet + 解析（domain/sub/ip/range/cidr/asn/url/batch/file）
- ScanPolicy 四拆 + preset + 快照
- 强类型 Contract + Converter + Reducer + Pipeline 模板
- SQLite 持久队列（lease/heartbeat/reaper）、Scheduler、WorkerPool、层级 RateController
- 展开预估 + 两阶段确认
- 五类目标流程；Scan 生命周期（create/pause(drain|graceful)/resume/cancel/retry/append_stage）
- Finding Merger + Observation + REST（projects/scans/targets/policies/assets/events）

**Phase B — Agent Interface**
- MCP 全套（项目/扫描/单能力/查询/画像/元信息）
- Profile 查询五件套

**Phase C — Web / Endpoint**
- Endpoint/API 提取器注册表 + list/query
- Web UI（Scanner Platform 视图）

里程碑映射：Phase A = M1–M3，Phase B = M4–M5，Phase C = M6–M7（分阶段见 `development-plan.md`）。

## 17. Phase 2 能力包（MVP 之后，契约先占位）

以下能力不进 MVP，但**能力名先在 `capability` 注册表占位**，避免后期改动 policy schema 成为 breaking change：

- `subdomain_bruteforce`：原生优先（`wordlist × target → dnsx 解析 + 泛解析过滤`，保持单二进制）；可选 shuffledns + massdns 加速器（配置门控）。
- `traffic_capture`：基于 proxify 的 MITM 流量捕获，为 Endpoint/API 提取提供最高置信度来源；同时可作为项目级上游出口代理。输入需要目标流量流经代理（无头浏览器 / 上游 katana / 手工浏览）。
- `vuln_intel`：**不纳入**（见 §12.1）。

## 18. 实施优先级（冻结 schema/API 前必须落地 P0）

```
P0：Job 强类型 Inputs；Stage 强类型契约 + Converter；展开预估 + 两阶段确认；
    Observation；层级限速（host/group，跨 scan）；API 提取器注册表；
    Policy 四拆（API 契约）；Scope@Job 物化 + egress 策略
P1：可变 Stage DAG（append_stage）；pause_drain/pause_graceful；
    队列领取粒度策略优化；Observation 幂等 + retention
```
