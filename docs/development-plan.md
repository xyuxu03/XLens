# XLens 开发规划

| | |
|---|---|
| 日期 | 2026-09-20 |
| 依据 | `architecture.md`、`adr/0001`–`0005` |
| 原则 | 每个里程碑结束仓库**可构建、可测试**（`make lint test build` 绿）；schema/API 契约随里程碑冻结；纯逻辑单测先行 |

## 总览

7 个里程碑交付完整愿景；M0 地基已在仓库中。

| 里程碑 | 交付物 | 架构章节 |
|---|---|---|
| **M0 地基** | 数据模型 + 存储层 + PD 适配器/能力契约/资产模型 | §4 §14 — **已完成** |
| **M1 Scanner Core 纯逻辑** | target / policy / pipeline / planner | §5 §8.7 — **已完成** |
| **M2 执行面** | queue / worker / rate + 适配器执行器重建 + Finding Merger/Observation | §7 §10 §12 — **已完成（含池化/速率注入/findings 回填/PG 队列集成）** |
| **M3 Scheduler** | Scan 状态机 / 依赖调度 / 反馈 / reaper / pause-resume | §3 §5.5 §6 — **已完成（含 SAN 反馈回路）** |
| **M4 Service + REST** | ScanService/QueryService/ProfileService + REST/SSE/scope 强制/estimate + serve 全量组装 | §10.4 §11 §15 — **已完成（真实网络验收通过）** |
| **M5 MCP** | 官方 go-sdk；47 工具全量集；stdio + /mcp 同端口同鉴权 | §11 — **已完成（client 全闭环 PG + 真实冒烟）** |
| **M6 Endpoint 提取** | 6 提取器注册表 + 合并去重 + endpoint 表 + REST/MCP 查询 | §9 — **已完成（fixture 金样本 + E2E）** |
| **M7 Web UI + 验收** | Vue3 控制台 + E2E + 部署加固 | §13 — **已完成** |

对应架构文档 MVP 范围：Phase A = M1–M3，Phase B = M4–M5，Phase C = M6–M7。
Phase 2 能力包（`subdomain_bruteforce` 原生+可选 shuffledns、`traffic_capture` proxify）见 `architecture.md` §17 与 ADR 0006。

---

## M0 地基（已完成）

仓库现有内容：

- `internal/scanner/model`：Scan/Stage/Job/TargetSet/Observation/Endpoint 数据模型 +
  `model.Store` 持久化接口（含 lease/heartbeat/reaper 语义）
- `internal/storage`：PG repos（project/asset/scan/stage/job/target_set/target/
  observation/endpoint/scan_event）+ goose 迁移（嵌入、serve 自动执行）+ `mem` 内存实现
- `internal/adapter`：PD 适配器（subfinder/dnsx/httpx/tlsx/naabu/alterx/asn/katana/
  nuclei/mapcidr/interactsh），PD 参数不出 adapter 边界
- `internal/capability`：能力接口 + DTO（零 PD，depguard 强制）
- `internal/core/asset`：14 类资产模型/归一化/图/scope/反向边
- `internal/config`、`internal/core/event`（旧 tmpl-sync 已由 tools/respack 取代）

当前出口状态：`make lint test build` 绿；`xlens serve` 仅提供 health（Scanner Core 落地前占位）。

## M1 Scanner Core 纯逻辑（无 IO，单测先行）— 已完成

已交付：

- `scanner/target`：7 类型识别/归一/去重、`ParseFile` 流式、ip_range 解析（family/reversed 校验）
- `scanner/policy`：四拆 `ScanPolicy`、stealth/normal/aggressive/custom preset、`Resolve`
  （preset → pipeline 默认 → 请求覆盖）、`Validate`、`Snapshot`
- `scanner/pipeline`：能力契约注册表（含 Phase 2 预留 `subdomain_bruteforce`/`traffic_capture`）、
  14 个注册 Converter、8 个内置模板 + `ValidateTemplate`（边类型/Converter 兼容校验）
- `scanner/planner`：`Plan`（DAG 物化 + 目标展开 + per-stage 策略快照）、
  `Estimate`（targets/addresses/prefixes/est_duration/exceeds + ASN 需先解析）+ 两阶段确认、
  `ShardCIDR`（≤65536 地址/shard）
- `model`：新增强类型记录（`ResolveName`/`ResolveRecord`/`PortTarget`/`PortRecord`/`ProbeTarget`/
  `ProbeRecord`/`TLSHost`/`CrawlRoot`/`CrawlRecord`/`VulnTarget`/`IPTarget`/`CIDRTarget`/`ASNInfo`）
- `core/asset`：新增 `TypeWebApp` + `NormalizeOrigin`（canonical origin）
- `internal/config`：新增 `engine.rate`（平台级跨 scan 限速上限）与 `policy.default_preset`；
  移除内存队列遗留 `engine.queue_size`

设计文档同步：`architecture.md` 补 §12.1 PD 引擎清单、§17 Phase 2 能力包、单能力/retry-rescan/
Reducer/WebApp/ratelimit 等章节；新增 `adr/0006`。

**测试**：表驱动单测（归一化边界、展开预估/预算触发、preset 合并优先级、Converter 启发、
模板 DAG 依赖、ASN 两阶段确认、CIDR/ip_range 分片）。无 DB、无网络；`make all` 绿。

## M2 执行面 — 已完成（核心组件 + M4 前置尾巴已交付）

已交付：

- `scanner/queue`：去重键 `hash(stage_id, canonical(records))`（排序 JSON + SHA256）、幂等
  `Enqueue`、lease/heartbeat/complete/fail 封装、`RunReaper`（默认 20s 周期）
- `scanner/rate`：层级令牌桶 `global→scan→group→host`，基于 PD `ratelimit`（global/scan 用
  `Limiter`，group/host 用 per-id 桶），跨 scan 共享、`Sweep` TTL 淘汰、`ForgetScan`
- `scanner/worker`：按能力 WorkerPool（`Config.Slots`）、lease→heartbeat（ttl/3，lease 丢失
  自动取消 job ctx）→execute→complete/fail 闭环；pause/cancel 中断的 job 以 retry 重新入队
- `scanner/reduce`：Reducer 注册表（第三个强类型接缝）——subdomain/resolve/port/http/tls/
  crawl/vuln/asn/generate → `asset.Finding`（含 WebApp 物化、反向边、has_vuln 反向边、
  cidr announced_by asn）
- `scanner/merger`：统一 Finding 摄取——egress 兜底（默认禁私有/loopback/链路本地/云元数据）、
  scope `strict|detect`（detect 打 `out_of_scope` 标签）、资产图 upsert + Observation append-only
- `scanner/exec`：capability（PD-free）→ `model.Executor` 桥——强类型 Inputs 解码、调用能力、
  Reducer 归约；query builder（policy → capability query 翻译，PD 参数不出边界）；
  9 个 executor builder（resolve/subdomain/port/http/tls/crawl/vuln/asn/generate）
- **速率注入 intra-job**（M4 前置）：`exec.Executor.WithRate(rate.Controller, class)` 在
  调 adapter 前逐 item 取 token（global→scan→group→host 跨 scan 共享；group 派生：
  IP→/24(v4)或/48(v6)，域名→注册域）；`CrawlQuery.RateLimit` 落 katana；PPS 归 port_scan
- **adapter runner/client 池化**（M4 前置）：nuclei 用 `ThreadSafeNucleiEngine`（模板一次
  加载、共享 parser 缓存、per-job targets/filters/callback）；dnsx client、tlsx service、
  subfinder runner 按选项哈希经 `adapter/adapterpool` 池化（独占 checkout + 回调注入）；
  httpx/naabu 因目标内嵌构造保持 per-call（注释说明）
- **PG 队列集成测试**（M4 前置）：`XLENS_TEST_DSN` 门控全部跑通——修复
  `FOR UPDATE OF j SKIP LOCKED` 语法错误（此前 PG 测试从未真正执行）、
  truncate CASCADE 测试隔离、修正 dedup 断言
- **findings 计数回填**（M4 前置）：`scanner/count.StageFindings`（emit 路径 atomic 计数）
  → scheduler `WithFindings` 折叠进 `Stage.Findings`（`UpdateStageProgress` 持久化，
  重启后以存量为准取 max）→ `ScanProgress.Findings`
- **网络冒烟**：真实 adapter 对 scanme.sh 全链路（见 M4 验收）

**测试**：mem 全链路（lease 竞争/续租/reaper 回收/重试上限/失败重投）、`-race` worker、
限速层级与淘汰（含 burst 后 pacing 断言）、Reducer/merger（scope strict/detect、egress、
Observation）、exec 端到端（fake capability → reduce → merger → mem store，9 builder 全覆盖）。

## M3 Scheduler — 核心已交付

已交付：

- **持久化增量**（`0002_stage_io.sql`）：`scan_stage.inputs`（自描述输入边，支撑
  append_stage）、`stage_output`（上游强类型记录，下游物化来源）、`stage_cursor`
  （per-(stage,source) 物化游标，重启安全）；`target.seq` 约定为 1-based
  （游词语义 `seq > last`，0-based 首目标会被跳过）
- `scanner/scheduler`：
  - 状态机：pending→running→(pausing→paused / cancelling→cancelled)→completed/failed，
    定点迭代（解锁→物化→结算，最多 64 pass）
  - 依赖扇入：deps 终态解锁下游；dep 失败则下游 cancelled；stage 在"deps 终态 + 无在途
    job"时结算（done/failed）
  - 物化：target_set 游标分页 / 上游 stage_output 游标分页 → Converter → 按 batch 切片
    → 幂等入队（dedup key）
  - 生命周期：`Pause(drain|graceful)`（graceful 经 cancel 注册表中断在途 job 并重投）、
    `Resume`、`Cancel`、`Retry`（仅重投 failed/dead + 重开 stage）、`AppendStage`（可变 DAG）
  - `LeaseJob` 只服务 pending/running 的 scan（PG join / mem 同语义）——pause_drain 的存储级根基
  - scan_event 全程落库（SSE 回放基础）
- `scanner/cancel`：进程内 (scan, job)→cancel 注册表，worker 挂接、scheduler 触发
- `scanner/exec`：executor 增加阶段输出记录（capability result → model 记录 → stage_output）

M4 前置尾巴已交付（原 M3 收尾项）：

- **反馈轮次/预算递增**：`full_recon` 的 resolve stage 挂 `Feedback` 边
  （tls 证书 SAN → `tls_records_to_resolve_names` → dnsx 再解析，架构 §8.1）；
  `tls_inspect` 契约改为产出 `tls_records`（`model.TLSRecord` 落 stage_output）；
  反馈边允许前向引用（`InputEdge.Feedback`，不进 Deps、不 gate 首轮物化）；
  scheduler `checkFeedback`：settled stage 在反馈边有未消费记录且
  `Round < MaxRounds && BudgetUsed < Budget` 时重开（pending → 物化增量消费 →
  `Round++`、反馈轮入队数计入 `BudgetUsed`）；`0003_stage_feedback.sql` 持久化
  feedback jsonb；事件 `stage_feedback`
- **findings 回填 stage**：见 M2（`scanner/count` + scheduler 折叠）
- **WakeScan 单线程化**：wake 信号统一走 Run 循环，消除并发 evaluate 造成的
  scan_started/stage_started 重复事件

遗留（非硬前提）：`LISTEN/NOTIFY` 替代轮询（M4 后优化）。

**测试**：端到端（planner→scheduler→worker→exec→reduce→merger→mem，service_scan 三阶段
依赖解锁与资产落地）、pause(graceful)/resume/cancel 生命周期、`-race`、
**SAN 反馈回路 E2E**（full_recon 7 stage 全 fake 链路：round=1、budget≥1、SAN 子域/IP 落图、
findings 回填、scan completed）、stage feedback PG roundtrip。

## M4 Service + REST — 已完成

- **全量组装进 `xlens serve`**（MVP 单进程控制面+执行面）：PG pool → Migrate →
  storage.Store → planner(mapcidr) → queue → rate.Controller（engine.rate 配置 + 桶清扫）→
  9 能力真实 adapter + 池化 executor（含 rate 注入）→ merger emit factory
  （项目 scope/egress + scan scope_enforcement + findings 计数）→ cancel registry →
  scheduler + worker pool → service → REST/SSE
- `internal/service`：ScanService（create/estimate/pause/resume/cancel/retry/append/get/
  list/results/events、ParseTargets 预览）、ProjectService（scope/egress）、
  QueryService（assets/graph/endpoints）、ProfileService（domain/ip/cidr/webapp/service
  五画像，现存储聚合不新建引擎）
- `internal/api` REST `/api/v1`：projects(+scope PATCH)、targets/parse、policies、
  pipelines、scans 全生命周期、scans/:id/results、scans/:id/events、
  **scans/:id/stream（SSE，since_seq 回放 + 1s 轮询直播 + keepalive）**、
  assets(+graph)、endpoints、profiles 五件套；Bearer 鉴权（token 非空即启用）
- scope 双层强制（入口 `enforceEntryScope` 422 + merger Job 物化层）；
  egress 项目级（deny_private/deny_metadata/allow_cidrs/deny_cidrs），默认安全
- 展开两阶段确认：`Exceeds && !confirm` → 202 + estimate + requires_confirmation

**测试**：**PG 后端 E2E**（`cmd/xlens/e2e_pg_test.go`，XLENS_TEST_DSN 门控）——
全 runtime（真实 PG 队列/调度/worker/merger + fake 能力）跑 REST 全流程：
project → scan → completed → findings 回填 → results/assets/observations → events；
estimate/confirm（/8 超预算 202）；scope 越界 422；Bearer 401。
**真实网络验收**：`xlens serve`（本地便携 PG）+ REST 三条流程全通——
domain（dns pipeline，真实 dnsx 解析 scanme.sh→IP）、
ip/service_scan（真实 naabu connect 80/443 → httpx → tlsx 证书，ip→port→service→url→webapp→certificate 全链 + 7 observations）、
cidr /32（展开分片路径 port_scan）；SSE 事件流零重复；pause(graceful)/cancel 生效。

## M5 MCP — 已完成

- **官方 go-sdk 接入**：`github.com/modelcontextprotocol/go-sdk v1.8.0`（vendor 随仓库）
- `internal/mcp`：**47 个工具**（服务层薄封装，与 REST 完全同权）——
  项目（create/list/get_project）、扫描全生命周期（create_scan/estimate_scan/
  get_scan/list_scans/cancel/pause/resume/retry/append_stage/get_scan_results/
  get_scan_events）、便捷 scan_*（domain/subdomain/ip/cidr/ip_range/asn/url/batch，
  按目标类型选择 pipeline）、单能力 6 件（run_dns/scan_ports/probe_http/
  inspect_tls/crawl_web/run_nuclei，新增单阶段模板 http_probe/tls_inspect/crawl，
  全部经同一 planner 物化为单 Stage Scan，无绕过路径）、查询（list/search/
  get_asset/graph/list_urls/list_endpoints/get_endpoint/list_apis/get_webapp_apis）、
  画像 5 件（参数按画像命名：root/ip/cidr/origin/service）、元信息
  （list_capabilities/list_pipelines/list_policies）、OOB（oob_new_session/
  oob_get_interactions，oob.enabled 配置驱动）
- **传输**：`/mcp` streamable-HTTP 挂主 HTTP 端口、同一 Bearer 鉴权（MCP stdio 本地免鉴权，
  `xlens mcp` 子命令）；长任务返回句柄，`get_scan` 轮询 + `get_scan_events(since_seq)` 增量
- **service 扩展**：ASN 目标预解析（AS→前缀→CIDR targets，estimator 统一走展开预算
  两阶段确认，§8.6）；OOBService（会话注册表 + 交互缓冲 + 裁剪）；`Estimate` 回填
  `RequiresConfirmation`；`ListCapabilities` 元信息
- cmd 重构：`buildRuntime` serve/mcp 共用（单进程控制面+执行面），可选组件注入
  （ASN 解析器、OOB detector、nuclei OOB 联动）

**测试**：进程内 MCP client（官方 SDK）全闭环（PG runtime）：建项目 → list meta →
estimate（超预算 requires_confirmation）→ create_scan 无 confirm 被拒 → scan_domain
跑到 completed（findings 回填）→ events/results/list_assets/domain_profile →
终态 scan 上 resume 得到干净 tool error；`/mcp` 无 token 401 / 有 token 过闸；
真实 serve 冒烟：MCP initialize 握手 + tools/list（47）+ run_dns 对 scanme.sh
真实解析出 IP 落图。

## M6 Endpoint 提取 — 已完成

- `internal/extract` 提取器注册表（纯 Go，无 PD）：**OpenAPIExtractor**（6 个 spec 位置
  + docs/redoc 页面内嵌 spec URL 发现；OpenAPI3/Swagger2 paths→method+参数，
  authoritative）、**GraphQLIntrospector**（introspection 查询 → Query/Mutation/
  Subscription 操作，policy 门控默认关）、**KatanaExtractor**（爬取记录本身，
  静态资源过滤）、**JSStaticExtractor**（fetch/axios/$.ajax/xhr.open + API 路径字面量，
  模板字面量支持，跨域引用丢弃）、**HTMLFormExtractor**（tokenizer 解析 form
  action/method/命名输入，GET→query/其它→body）、**ResponseExtractor**
  （JSON 响应字段提示，weak）；`Merge` 按 (method, url) 去重，
  authoritative > candidate > weak，参数取并集
- capability `APIExtractor` 接口（PD-free）+ `adapter/apiextract` + `exec.APIExtract`
  builder（crawl 记录 → origins 派生 + 记录集；policy `ExtractOptions` 门控，
  `DefaultExtract` = 全开除 GraphQL）+ `api_extract` Reducer（Endpoint finding
  `METHOD URL` + belongs_to webapp 反向边）
- **merger 端点 upsert**：Endpoint finding → endpoint 表（(project,method,url) 键、
  first_seen/last_seen、params 持久化）——第三个查询面与资产图并存
- 存储：`GetEndpoint`（PG+mem）；service/REST 查询：list_urls、get_endpoint、
  list_apis（authoritative 过滤）、get_webapp_apis（origin 前缀）——REST 与 MCP 同步交付
- api_discovery 管线（crawl→api_extract）全链可用

**测试**：6 个提取器 fixture 金样本（OpenAPI 含参数/requestBody、docs 页内嵌 spec、
GraphQL introspection 响应、JS 多模式调用 + 跨域丢弃、表单 GET/POST 参数语义、
JSON 响应字段）+ 合并去重/置信度优先/参数并集单测 + **api_discovery E2E**
（mem + 本地 fixture 服务器 + 真 apiextract 适配器：endpoint 表/资产/边/
QueryService 全断言）。

## M7 Web UI + 验收 — 已完成

**后端为 M7 前端补齐的契约**（前端 AI 对接定稿后落地）：

- `GET /api/v1/scans/:id/targets`：目标摘要（target set + by_type 计数 + seq 游标分页目标页）
- `GET /api/v1/scans/:id/summary`：概览各类型资产计数（observation GROUP BY DISTINCT subject，
  大扫描精确计数）+ progress
- `GET /api/v1/scans/:id/results?type=`：服务端按资产类型过滤（各标签页分页拉取；
  MCP get_scan_results 同步支持 type）
- `PATCH /api/v1/projects/:id/egress`：egress 编辑（键校验：deny_private/deny_metadata/
  allow_cidrs/deny_cidrs，非法键 422）
- `GET /api/v1/capabilities`：能力注册表元信息（系统信息页）
- 兼容性确认：`GET /scans?project_id=`、`GET /scans/:id`（含 stages/progress）、
  events/SSE、list_assets(type/search/scan_id)、根域名 domain 资产由关系目标物化
  （subdomain_of 反向）、policies/pipelines 均已在位

- Vue3 + TS + Vite + Naive UI；REST + SSE
- 视图：Dashboard / Projects / Targets（estimate 预览）/ Scan Profiles / Pipelines /
  Scans（实时详情：进度/速率/队列深度/事件流）/ Assets（Domains/IPs/Ports/Services/
  WebApps/Endpoints/APIs/Certificates/Technologies/Findings）/ Scan History（diff）
- E2E 验收：domain / ip / cidr 三条全流程；部署加固（compose / SYN 特权 profile / systemd）
  与部署文档核对

**M7 收尾交付（本次）**：

- **登录**：登录页双模式（账号密码 + 访问令牌切换；随后账号系统落地，真实模式默认账号密码，
  令牌登录保留为 master/Agent 入口）
- **部署**（后被单二进制化取代，见 P0）：曾交付 web Dockerfile + nginx 反代 + compose
  覆盖文件，随 ADR 0007 决策全部移除
- **CI**：golangci-lint 固定 v2.13.2（配置为 v2 格式，@latest 有漂移风险）；新增 web job
  （pnpm install/typecheck/build）
- **验收**：`pnpm typecheck/lint/build` 全绿（0 error）；真实 E2E（PG 18 + `xlens serve`
  + 真网络 scanme.sh）：domain（web_discovery 三阶段、webapp/url/cert/service 落地、
  画像/summary/events 可查）、ip（service_scan 端口链）、cidr（/32 port_scan）、
  两阶段确认（预算收紧 → exceeds → 无 confirm 创建返回 202 且不建 scan）

**出口**：E2E 绿；部署文档与现实一致。

---

## 单二进制化（P0–P6，2026-09 起）

M7 完成后，部署形态按 [ADR 0007](adr/0007-single-binary.md) 从 docker-compose 转向
**Go 单二进制**（`xlens web` 单模式，服务器自托管部署；原计划的 `cli` Wails 桌面模式
已取消，见 ADR 0007 修订记录）。
PG 使用面已全量审计（58 条 SQL：76% 机械替换、21% 轻改写、3 条语义重写），审计结论：
**SQLite 唯一引擎、无架构性障碍**。

| 阶段 | 内容 | 状态 |
|---|---|---|
| **P0** | 移除 Docker 全部部署资产（9 文件）+ deploy 文档重写（二进制/systemd/SYN setcap）+ ADR 0007 | **已完成** |
| **P1** | `internal/dirs`（三平台标准目录矩阵 + 便携模式）+ config 首启自动生成 + 日志双 writer（console+轮转文件）+ `--data-dir` flag | **已完成** |
| **P2** | SQLite 唯一存储引擎：**原地替换** `internal/storage`（pgx → database/sql + modernc.org/sqlite，不做 driver 抽象）；迁移集改 SQLite 方言（0001–0004 合并为单文件）；三条语义重写（租约 BEGIN IMMEDIATE / 资产+边+观测 Go 侧合并）；存储一致性套件常跑无门控；`xlens serve` 零外部依赖冷启动 | **已完成（真网络 E2E 通过）** |
| **P3** | `internal/webui` embed Vue dist + gin SPA 回退；tools/respack 模板打包器（gzip tar 内嵌，SHA 版本戳）+ 首启释放；`make release` 单管线下线 | **已完成（177MB 产物，13755 模板释放/SPA/API 验证）** |
| **P4** | 入口定名 `xlens web`（保留 `serve` 别名）+ usage 更新；**取消 `cli` 桌面模式**（ADR 0007 修订，web-only） | **已完成** |
| **P5** | 首启初始化：开放注册 + **首个注册事务内原子成为 system_admin**（并发安全）+ 三角色（system_admin/admin/viewer）+ 前端初始化向导 | **已完成（service/storage/e2e 测试通过，system_admin 硬保护落地）** |
| **P6** | 文档全面收尾 + web 全量回归（domain/ip/cidr） | **已完成（release 产物真网回归：冷启动/向导/三流水线/MCP/SSE 全通）** |
| **P7 收尾** | scan_event retention 实际落地（`events.retention_days`，默认 30 天、0=永久；启动 + 每 6h 后台清理，迁移 0002 索引）+ release 版本号注入（`git describe` → `main.version`） | **已完成** |
| **P8 审计修复 + 出站代理**（ADR 0008） | 真网审计 P0/P1：①capability 选项随 job 快照下发（tech_detect 等 9 类选项活路径，迁移 0003 job.policy 列）②egress/scope 扫侧强制（exec.guard，显式 deny 优先）③通配符 SAN 剥 `*.` ④统一出站代理 netx + 5 引擎矩阵 + 项目开关 use_proxy ⑤/mcp 同 Bearer 支持 JWT ⑥生命周期错误 409、override 严格解析 422、scan_completed 事件带统计、profile 缺参 422、预设默认 tech_detect | **已完成（单测 + e2e 全绿）** |

### 事件驱动资产发现（D 系列，ADR 0009，2026-09-22 起）

产品面收敛：用户/Agent 只选"发现策略"，平台自主扩展资产图；Pipeline 降级为内部实现。

| 阶段 | 内容 | 状态 |
|---|---|---|
| **D1 事件与日志** | merger 路径发射 `asset_discovered` 领域事件（复用 scan_event：SSE/retention 免费继承）+ e2e 验证 | **已完成（e2e 闭环）** |
| **D2 策略引擎** | `internal/discovery` 注册表（subdomain/web/network/full/tls，数据驱动 + pipeline 合约校验）；触发 = feedback 机制泛化（游标增量 + MaxRounds/Budget 防环）；planner 显式模板注入；新 converter resolve→probe 直探（web 策略免端口扫描）+ resolve→tls；REST /strategies /discoveries + MCP discover_assets/list_strategies/list_discoveries | **已完成（含 SAN 回流闭环 e2e）** |
| **D3 vuln 策略** | nuclei 精选 tag（unauth≈355/exposure≈153/misconfig≈16/default-login≈13，按 14132 模板库实测）在存活 web 资产上运行，tag 经 job 能力选项快照直达 nuclei（ADR 0008 通道）；高级自选 tags（Params.Tags，默认精选预设可覆盖） | **已完成（e2e：tags 直达 + 漏洞资产落库）** |
| **D4 前端** | 新建发现页：6 策略卡片 + 高级折叠（深度/预算/vuln tags）；详情页"发现时间线"tab（asset_discovered/反馈轮次 NTimeline）+ 策略标题映射；设置页 Pipeline tab 移除（旧入口隐藏，API/MCP 保留兼容） | **已完成（typecheck/lint/build 全绿，真网演示通过）** |
| **D6 打点能力增强**（ADR 0009 修订二） | BugBounty/HVV 导向审计四件套：katana KnownFiles/FormExtraction/ScrapeJSResponses 默认开；JS 秘密挖掘（18 规则）→ secret 资产类型全链路；端点 from 溯源列（迁移 0005）；主动子域爆破 brute stage（alterx 接线 + 内嵌字典，no_brute 可关，泛解析过滤）+ FollowRedirects 默认开 + vuln severities + subfinder 凭据可见 + 资产关系抽屉；真网健壮性五修（counts SQL / web reaper 缺失 / job 执行死线 / pause 注册竞态墓碑 / wildcard 污染） | **已完成（ksyun 真网双策略验收：子域 2→248、15 webapp、14 带 from 端点；make all 0 issues）** |
| **批次 1 扫描健壮性**（实测实例定位） | 六修：①thread-safe nuclei 引擎不兼容 WithSandbox/WithProxy → 拆分 sharedOpts（快路径不带 sandbox/proxy，代理/RestrictLocalNetwork 降级为 job 级单实例引擎）②preset ExecutionPolicy（并发/超时）从未下传 → `exec/exec_overlay.go` 覆盖 base query ③能力 Timeout=0 → JobTimeout 回退 DefaultJobTimeout（封顶 1h）+ `planner.fillExecutionDefaults` ④NXDOMAIN 假阳性子域 → reducer 丢弃空应答 ⑤内网目标 0 资产 → `merger.DefaultEgress()` 默认 `deny_private=false`+`deny_metadata=true`（显式 scope 覆盖私网安全网），丢弃改 Warn ⑥worker 执行前写 running 状态 | **已完成（go test -race 全绿）** |
| **批次 2 认证注入 + DAST**（实测内网认证 SPA） | 2-A 项目级认证注入：`policy.AuthOptions{headers,cookies}` → planner stage 快照 → exec `authHeaders`（HTTP 优先于能力 headers，Cookie 折叠为 Cookie 头）→ katana/httpx CustomHeaders、nuclei WithHeaders（池化 key 纳入 auth）；`ProjectService.UpdateAuth`+validateAuth → `project.config.auth`（无迁移）；REST `PATCH /projects/:id/auth`；MCP create_project auth；前端项目详情「认证配置」卡。2-B DAST：discovery `Params.dast` 追加 `dast` tag（251 个 fuzzing 模板）+ crawl 阶段 + `crawl_records_to_vuln_targets` 喂参；前端新建扫描「DAST 深度检测」开关 | **已完成（单测 + 链路测试全绿）** |
| **批次 3 UI 一致性 + 分页** | MCP 设置页合并单 Card（Xshell 范式）；页头菜单图标统一（route.meta.icon）；扫描列表服务端分页（`ScanRepo.CountScans` + `GET /scans?with_total=1 → {items,total,offset,limit}` + 前端 `fetchListScansPaged`+`NPagination`） | **已完成（0 issues，typecheck/lint 通过）** |
| **M11 流程编排**（ADR 0010） | a 定时调度（自实现 cron 5 字段 + 30s tick + 启动追赶 + RunNow）；b 资产 Diff（`Since` 查询 + `ScanService.Diff` + REST `/scans/:id/diff` + MCP `scan_diff`）；c 通知渠道（webhook HMAC/飞书/钉钉/企微/Server酱/Telegram + 事件订阅 drain 游标 worker + 密钥掩码 + 前端设置页）；d 报告导出（`ScanService.Report` 聚合三格式 md/json/html + REST `/scans/:id/report` 附件下载 + MCP `export_scan_report` + 前端「导出报告」下拉） | **已完成**（M11 全量；真网冒烟：通知 test/scan_completed/new_assets 三链路 + HMAC 签名 + 定时→扫描→通知联动 + 三格式报告下载全通；go test -race 31 包全绿、lint 0 issues、web typecheck/lint/build 绿） |
| **批次 4 安全/完整性小修** | 六项收口 M12 遗留：①通知渠道 per-kind 配置键校验（`notify.ValidateConfig` 合同随发送方，422 即时失败，掩码 `******` 回写兼容 + 前端必填标记）②SSE 死代码移除（路由/handler/前端 subscribe 助手，5s 轮询保留）③viewer 角度 secret 脱敏（`asset.MaskedAsset(s)` 值保前4后2 + `context` 属性清洗；覆盖 REST 六输出面：assets 裸数组/with_total/单查/graph/results/diff + 报告 `WithSecretMasking` 三格式 + 通知 new_assets 行；agent 静态 token/admin 明文）④删除端点（`DELETE /projects/:id` 级联 + 通知渠道转全局 + 活跃扫描 409；`DELETE /scans/:id` 终态限定 409 + 资产保留（FK 级联 stages/jobs/events/observations/outputs）+ MCP `delete_project`/`delete_scan` + 前端确认弹窗）⑤guard 代理池引用计数 + 10min 空闲回收（回收安全论证：subfinder 池键=原始上游、nuclei 单引擎 job 级；`guardProxyURL` 返回 release 闭包）⑥nuclei raw-TCP 残留面注释化 + `restrict_local_network` 默认值回归测试 | **已完成（make ci 全绿：lint 0 / test 全过 / build ok / web 四步绿）** |
| **批次 A/B 认证收口 + 捕获进流水线（v0.2.1）** | ①**认证四路贯通**：`ExtractQuery.Headers` + apiextract `headerTransport`（RoundTripper 包装，一处注入覆盖 openapi/graphql/js/secrets 全部 fetch）——修复认证站点 `/openapi.json`、GraphQL introspection 静默 401 的真缺口；`adapters.katana.headless`（vendored katana v1.7.0 的 `pkg/engine/headless` 存在但从未被 import，补接线后 `go mod vendor` 带入）+ Chrome 存在性预检回退 standard；扫描创建 cookie 预检（带凭据 GET 首域名目标，401/403 → `auth_invalid` 事件，fire-and-forget）②**traffic_capture 进流水线**：`exec.TrafficCapture` 执行器（katana 驱动流量过 per-job MITM 窗口，`capture.Driver` 信号量限并发（8）、上游链经 guard 代理保持逐跳强制）；两路产出——爬虫链接视图 + MITM 交换视图都落 crawl_records 供 api_extract；reducer 双视图分治（CapturedRequest → authoritative Endpoint + URL + webapp 边，CrawlResult → 纯 URL）；**fork 第三补丁**：martian `SetRoundTripper` 用 `ProxyURL(nil)` 覆写 proxify upstream 传输的 Proxy 闭包（上游 HTTP 链从未生效）→ 改走 `SetDownstreamProxy` 缝隙（transport Proxy + CONNECT 拨号都接通），Run() Fatal→返回 error；新模板 `traffic_api`（http→capture→api，capture 阶段 `Options{enabled:true}`），full_recon 加 optional capture（无 Options=惰性，默认行为不变）③顺带修：katana StandardWriter 用 gologger.Silent 把每个 URL 打进服务器 stdout——换 discardWriter | **已完成（make ci 全绿；实测：真实进程 traffic_api 3 阶段全绿 0 failed，MITM 收割 robots/sitemap 为 authoritative 端点、根链接经 api_extract 为 candidate，日志零噪音；真实 katana+真捕获窗口集成测试过；massdns/auth 既有测试全过）** |
| **批次 5 审计日志 + 自托管 CI** | 两项收口 M12 遗留：①全链路审计日志（迁移 0011 `xlens_audit_log` + `internal/core/audit` 包 + AuditService；写入 fire-and-forget——审计失败仅 Warn 日志、绝不阻断被审计操作，nil-safe 可无条件接线；actor 归因贯通 REST auth 中间件与 `/mcp` 门（新增 `MCPPrincipal`：agent / `mcp:<name>` / 控制台用户 / local；未认证回退 system），服务层经 `audit.ActorFrom` 读回；记录点——API 层 login 成败（actor=尝试用户名+ClientIP+原因）/registered/用户增改/MCP token 签发吊销/服务开关，服务层 scope/egress/auth 变更（值精简 detail）/项目与扫描删除/渠道 CRUD；读路径 `GET /audit-logs` system_admin 专属（viewer/agent 403）+ action/actor/object_type/object_id/since/until/limit/offset 过滤 + `with_total` 分页信封；保留期 rides `events.retention_days` 同一 6h janitor；前端"设置→审计日志"页（动作/操作者/时间窗过滤 + 远程分页 + 动作/actor 标签）②CI 切自托管 runner（GitHub 托管受 billing 限制；`runs-on: self-hosted`，触发仅 push(main)+workflow_dispatch、**无 pull_request 触发**——fork PR 的不可信代码永不上机；runner 用户预装 Go 1.27.1（~/tools/go）/golangci-lint v2.13.2（~/go/bin）/node22+corepack pnpm@10.17.1/git/gcc；实测定档：2C/1.9G 内存扛不动 golangci-lint ~4.5G 单进程工作集（35min+ 磨 swap 后放弃）→ CI 走 `make ci XL_LINT=vet`（go-vet 档 ~4min + test/build/web 与本地一致），服务器扩 6G swap 兜底 race 编译，完整 golangci-lint 留作本地纪律 `make lint`） | **已完成（make ci 全绿；实测：注册/登录成败留痕带 actor+IP、MCP delete_project 归因控制台用户、前端页渲染+动作筛选生效、viewer 403）** |
| **Phase 2 能力包（v0.2.0）** | ①**traffic_capture 流量捕获**（ADR 0012）：内嵌 proxify（本地 fork `third_party/proxify` + replace——上游 v0.0.16 logger 异步 DumpRequest 与 martian 隧道转发竞抢请求体，fork 在库模式丢弃事务）；`proxy.capture_enabled/capture_listen/capture_project` 配置门（默认关/loopback/必填归因项目，项目名≠id 时 fail-fast）；CA 首启自动生成（`<data>/capture-ca`，0600）+ `GET /capture/ca` 下载安装（HTTPS MITM）；OnResponse 异步队列→ingester：Endpoint 行（`traffic_capture`/`authoritative`）+ URL 资产 + webapp 归属边（走 Graph，无 observation——scan_id FK 语义保持）；项目 scope 非空丢弃范围外（dropped 计数）；(method,url) 30s 去抖；CONNECT/代理自身/非 http(s) 过滤；Start 端口预检+可连确认（防 gologger.Fatal 杀进程）；分层：契约 `capability.CaptureRuntime`（PD-free）→ adapter → service 薄包装（nil-safe）→ api 只读两端点②**massdns 可选加速器**：`adapters.brute.massdns_path`（默认空=纯 Go 原生）；dnsx `WithAccelerator`——批量 ≥200 名走外部二进制（stdin 域名表 + 临时 resolvers 文件 + `-o Sn` 解析 ANSWER 行 + root 运行 `--root`），命中集逐一 dnsx 补全 CNAME/CDN/泛解析（正确性闸门不跳过）；空命中=最终答案；失败回退原生③**顺带修复 v0.1.x 生产级 bug**：cancel 与阶段物化竞态使 job 落入"取消黑洞"（LeaseJob 过滤 cancelling 扫描 → 永不租走 → `finishCancelling` 永等 → 扫描卡死 cancelling → 项目删除 409 死锁）——`finishCancelling` 对晚到 queued job 重扫，确定性回归测试 TestCancelSweepsLateQueuedJobs（旧代码红灯 5s 卡死） | **已完成（make ci 全绿；实测：真实服务 capture 开启，curl 经代理 HTTP + HTTPS MITM（--cacert CA）命中全落端点表，范围外 dropped，CONNECT 不噪音，captured/dropped 计数准；massdns 假二进制 + dnsx 委托/回退/空命中三态测试；delete e2e 10/10 通过——此前 ~2/4）** |

原则：每阶段结束 `make all` 全绿、可独立交付；P0–P2 无依赖可连续推进，P3/P4 依赖 P1/P2。

---

## 测试策略（贯穿）

- 单元测试：mem + fake capability，无外部依赖（`make test`）
- 存储一致性套件：mem + SQLite 常跑（P2 起，临时文件库，无门控）
- 网络冒烟：`XL_IT_NETWORK=1`（M2 起恢复，小目标真实链路）
- 契约测试：REST/MCP 输出 schema 与文档一致（M4 起）
- 每个里程碑结束 `make lint test build` 全绿后才进入下一个
