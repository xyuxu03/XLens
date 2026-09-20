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
| **M2 执行面** | queue / worker / rate + 适配器执行器重建 + Finding Merger/Observation | §7 §10 §12 — **核心已交付** |
| **M3 Scheduler** | Scan 状态机 / 依赖调度 / 反馈 / reaper / pause-resume | §3 §5.5 §6 — **核心已交付** |
| **M4 Service + REST** | ScanService/QueryService/ProfileService + REST/SSE/scope 强制/estimate | §10.4 §11 §15 |
| **M5 MCP** | 全量工具集（项目/扫描/单能力/查询/画像/元信息/OOB） | §11 |
| **M6 Endpoint 提取** | 提取器注册表 + endpoint 存储与查询 | §9 |
| **M7 Web UI + 验收** | Vue3 控制台 + E2E + 部署加固 | §13 |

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
- `internal/config`、`internal/core/event`、`tools/tmpl-sync`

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

## M2 执行面 — 进行中（核心组件已交付）

已交付：

- `scanner/queue`：去重键 `hash(stage_id, canonical(records))`（排序 JSON + SHA256）、幂等
  `Enqueue`、lease/heartbeat/complete/fail 封装、`RunReaper`（默认 20s 周期）
- `scanner/rate`：层级令牌桶 `global→scan→group→host`，基于 PD `ratelimit`（global/scan 用
  `Limiter`，group/host 用 per-id 桶），跨 scan 共享、`Sweep` TTL 淘汰、`ForgetScan`
- `scanner/worker`：按能力 WorkerPool（`Config.Slots`）、lease→heartbeat（ttl/3，lease 丢失
  自动取消 job ctx）→execute→complete/fail 闭环；pause/cancel 中断的 job 以 retry 重新入队
- `scanner/reduce`：Reducer 注册表（第三个强类型接缝）——subdomain/resolve/port/http/tls
  → `asset.Finding`（含 WebApp 物化、反向边、technology/cdn/certificate 提取）
- `scanner/merger`：统一 Finding 摄取——egress 兜底（默认禁私有/loopback/链路本地/云元数据）、
  scope `strict|detect`（detect 打 `out_of_scope` 标签）、资产图 upsert + Observation append-only
- `scanner/exec`：capability（PD-free）→ `model.Executor` 桥——强类型 Inputs 解码、调用能力、
  Reducer 归约；`OptionsFromPolicy`（policy → capability query 翻译，PD 参数不出边界）

待办（M2 收尾 / 随 M3）：PG 队列集成测试（`XLENS_TEST_DSN`）、速率控制器注入 adapter 的
intra-job 请求路径、adapter runner/client 池化、网络冒烟（`XL_IT_NETWORK=1`）。

**测试**：mem 全链路（lease 竞争/续租/reaper 回收/重试上限/失败重投）、`-race` worker、
限速层级与淘汰、Reducer/merger（scope strict/detect、egress、Observation）、exec 端到端
（fake capability → reduce → merger → mem store）。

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

待办（M3 收尾）：反馈轮次/预算计数（Round/BudgetUsed 字段已建，递增逻辑随 SAN 反哺模板）、
`LISTEN/NOTIFY` 替代轮询、findings 计数回填 stage。

**测试**：端到端（planner→scheduler→worker→exec→reduce→merger→mem，service_scan 三阶段
依赖解锁与资产落地）、pause(graceful)/resume/cancel 生命周期、`-race`。

## M4 Service + REST

- ScanService（create/estimate/pause/resume/cancel/append/get/list/results）、
  QueryService（assets/graph/urls/endpoints）、ProfileService（五个 profile 查询）
- REST `/api/v1`：projects/targets/policies/scans/assets/events + SSE；Bearer 鉴权
- scope 双层强制（入口 + Job 物化）；egress 默认兜底（禁内网/云元数据）

**测试**：契约测试（handler+service，mem 后端）；安全测试（跨项目/scope 过滤/egress）。

## M5 MCP

- 重新接入官方 go-sdk；stdio + streamable-http（同端口、同鉴权）
- 全量工具集：create_project/list_projects、create_scan/estimate_scan/get_scan/
  list_scans/cancel/pause/resume/append_stage/get_scan_results/get_scan_events、
  便捷 scan_*（domain/sub/ip/cidr/ip_range/asn/url/batch）、单能力、查询/画像、
  list_pipelines/policies、OOB（oob_new_session/oob_get_interactions）
- 长任务返回句柄；`get_scan` 轮询 + `get_scan_events(since_seq)` 增量

**测试**：进程内 MCP client 全闭环（建项目 → estimate → 确认 → 扫描 → 画像查询）。

## M6 Endpoint 提取

- 提取器注册表：OpenAPIExtractor / GraphQLIntrospector（policy 门控，默认关）/
  KatanaExtractor / JSStaticExtractor / HTMLFormExtractor / ResponseExtractor
- 统一输出 `EndpointCandidate{Source, Confidence}` → 合并去重 → endpoint 表
  upsert（first_seen/last_seen）
- `list_urls/list_endpoints/get_endpoint/list_apis/get_webapp_apis`（REST + MCP）

**测试**：各提取器本地 fixture 金样本测试；合并去重单测。

## M7 Web UI + 验收

- Vue3 + TS + Vite + Naive UI；REST + SSE
- 视图：Dashboard / Projects / Targets（estimate 预览）/ Scan Profiles / Pipelines /
  Scans（实时详情：进度/速率/队列深度/事件流）/ Assets（Domains/IPs/Ports/Services/
  WebApps/Endpoints/APIs/Certificates/Technologies/Findings）/ Scan History（diff）
- E2E 验收：domain / ip / cidr 三条全流程；部署加固（compose / SYN 特权 profile / systemd）
  与部署文档核对

**出口**：E2E 绿；部署文档与现实一致。

---

## 测试策略（贯穿）

- 单元测试：mem + fake capability，无外部依赖（`make test`）
- PG 集成：`XLENS_TEST_DSN` 门控（未设自动跳过）；CI 可加 postgres service
- 网络冒烟：`XL_IT_NETWORK=1`（M2 起恢复，小目标真实链路）
- 契约测试：REST/MCP 输出 schema 与文档一致（M4 起）
- 每个里程碑结束 `make lint test build` 全绿后才进入下一个
