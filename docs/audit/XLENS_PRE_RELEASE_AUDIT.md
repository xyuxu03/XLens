# XLens 全项目交付前总览审计（Pre-Release Audit）

- 审计日期：2026-11-16
- 审计对象：`/home/xyuxu/workspace/Projects/XLens`
- 基线提交：`0903d0cf feat(console): refresh XLens console UI and complete AI-native platform`
- 技术栈：Go 1.27.1、Gin、SQLite（modernc）、Vue 3、TypeScript、Naive UI、Vite、Eino/OpenAI 兼容端点
- 审计方式：真实代码与调用链审查、数据库迁移审查、前后端契约对照、现有测试审查、隔离故障复现、构建与只读检查
- 修改范围：本阶段未修改产品代码、数据库、配置或架构，仅新增本报告及 `/tmp/opencode/xlens-audit` 下的隔离审计产物

> **证据口径**：README、注释和状态枚举不作为完成证据。“已实现但未充分验证”表示找到真实实现和调用链，但缺少足够的独立动态验证。用户已说明正常扫描流程经过验证，本报告将其记录为用户提供的补充信息，不冒充本次独立复现结果。未发现问题的方面不强行列修复项。

---

## 1. 项目整体架构概览

XLens 是单进程、单二进制的 Scanner Platform + Asset Intelligence Platform：

```text
Vue Console / REST / MCP / AI Chat
                 │
                 ▼
       internal/api / internal/mcp
                 │
                 ▼
     project / scan / intel / platform / rules
                 │
                 ▼
 planner → scheduler → persistent queue → worker
                 │                         │
                 │                         ▼
                 │               capability executors
                 │                         │
                 │                         ▼
                 │       subfinder/dnsx/naabu/httpx/tlsx/
                 │       katana/nuclei/fingerprintx/extract
                 │                         │
                 ▼                         ▼
           stage_output/cursor       reducer → merger
                 │                         │
                 └──────────────┬──────────┘
                                ▼
                 SQLite（WAL、foreign_keys、busy_timeout）
                                │
                 assets / edges / observations / endpoints

Optional AI:
  AI Run → model → structured Insight / Action / Candidate
                         │
                         ├─ Assist：人工审批 → 独立扫描
                         └─ JS Candidate：规则复现后标记 promoted
```

### 架构事实

- 后端入口：`cmd/xlens/main.go`；默认启动 Web，同端口提供 REST、MCP 和内嵌控制台。
- 路由集中注册：`internal/api/router.go`，共检查到约 202 个 REST 注册项。
- MCP：`/mcp/core` 提供 6 个核心工具；`/mcp` 提供包含这 6 个工具在内的 34 个高级工具。
- 扫描执行：`planner → scheduler → queue → worker → exec → reduce → merger` 真实存在。
- 存储：`internal/storage/migrations/0001` 至 `0030` 共 30 个 Goose 迁移文件。
- SQLite 连接启用 WAL、`busy_timeout(10000)`、`foreign_keys(1)`、`synchronous(NORMAL)`，连接池上限 8。
- 前端：30 个 Vue 页面文件（含登录、403/404/500 等内置页），API 使用裸 JSON + HTTP 状态码，无统一 `{code,data}` 信封。
- AI 与正常扫描解耦，未配置模型不会阻止 planner/scheduler/worker 的创建和执行。

### 已确认的良好设计

- REST 与 MCP 主要复用 service 层，未发现两套独立扫描执行器。
- SQL 查询普遍使用占位符；资产属性筛选有 allow-list，未发现直接拼接用户 SQL 的路径。
- 项目 Scope、Egress、GuardProxy、目标预算和速率限制具有实际实现，不只是配置字段。
- 外部扫描能力主要通过 Go 库调用，未发现由用户输入拼接 shell 命令的执行路径。
- viewer 的非 GET 请求在服务端被拒绝，secret 资产在部分 REST 路径有专门脱敏。
- Markdown 使用 DOMPurify，后端设置 CSP、`nosniff`、防嵌套和 Referrer-Policy。
- 密码使用 Argon2id，JWT 使用 HMAC 并校验 token 类型与过期时间。
- 前端生产 Mock 仅在 `DEV && VITE_ENABLE_MOCK=Y` 时启用；未发现生产页面依赖 MSW fixtures 的证据。

---

## 2. 模块清单和完成度

| 模块 | 入口与核心实现 | 输入 → 输出 / 存储 | 前端入口 | 测试证据 | 完成度 |
|---|---|---|---|---|---|
| 启动与运行时 | `cmd/xlens/main.go` | 配置、DB、Worker、HTTP → 进程服务 | 内嵌 UI | 有多项 cmd 集成测试 | 已实现但未充分验证 |
| 配置管理 | `internal/config`、`internal/dirs` | YAML/env/flags → 校验后的配置 | 设置页 | `config_test.go`、`http_auth_test.go` | 已实现但未充分验证 |
| 项目管理 | `internal/api/projects.go`、`service/project` | 项目、Scope、Egress、Auth → project | 项目列表/详情 | 项目、删除、自动建项目测试 | 已实现但未充分验证 |
| 扫描任务 API | `api/scans.go`、`service/scan` | 目标、策略、Preset → Scan | 新建/列表/详情 | REST 和 service 测试 | 已实现但未充分验证 |
| 扫描规划 | `scanner/planner`、`recon`、`pipeline` | TargetSet → Stage 计划 | 策略选择 | planner/recipe/pipeline 测试 | 已实现但未充分验证 |
| 扫描执行适配器 | `internal/adapter/*`、`scanner/exec` | Job 输入 → 原始结果 | 无独立页面 | 多个真实适配器测试 | 已实现但未充分验证 |
| 资产归并 | `scanner/reduce`、`merger` | 原始结果 → Asset/Edge/Observation/Endpoint | 资产、画像、关系图 | reducer/merger 测试 | 已实现但未充分验证 |
| 任务调度 | `scheduler`、`queue`、`worker` | Stage/Job → 终态和游标 | 任务状态/阶段 | 大量正常与取消测试；本审计另有故障复现 | **存在缺陷** |
| SQLite 与迁移 | `storage/db.go`、`migrate.go`、30 个迁移 | 业务记录 → SQLite | 间接 | 临时文件库集成测试 | 已实现但未充分验证 |
| 资产查询 | `service/intel`、`storage/asset_repo.go` | 筛选/分页 → 资产与画像 | 资产搜索/详情/关系 | 查询与 dashboard 测试 | 已实现但未充分验证 |
| Endpoint / JS / Evidence | `extract`、`endpoint_repo.go` | Crawl/JS → Endpoint、Secret、Observation | 资产维度、Evidence 属性 | endpoint/extract 测试 | 已实现但未充分验证 |
| ICP | `enrich/icp`、`service/platform/icp.go` | 域名/任务 → ICP 结果和导出 | ICP 页、资产详情 | ICP client 与任务测试 | 已实现但未充分验证 |
| 计划与批次 | `service/orchestration` | Cron/多目标 → 独立扫描 | 计划、批次筛选 | schedule/batch 测试 | **存在缺陷**（预算确认绕过） |
| 规则库 | `service/rules`、`api/rules.go` | Nuclei/指纹/CDN/字典 → 文件与 DB | 规则页 | 上传、管理、seeder 测试 | 已实现但未充分验证 |
| 通知与情报监控 | `notify`、`enrich`、`platform/intel_monitor.go` | 扫描/监控结果 → 渠道、情报记录 | 通知、情报页 | 通知和监控测试 | 已实现但未充分验证 |
| REST/MCP | `api`、`mcp` | HTTP/JSON-RPC → 相同 service | MCP 设置 | REST/MCP E2E、工具数量/形状测试 | 已实现但未充分验证 |
| AI 基础分析 | `ai/service.go`、`ai/types.go` | Asset Evidence → Run/Insight | **无直接入口** | fake model 单测和 API 测试 | 部分实现 |
| AI Assist | `ai/assist.go`、`ai/einoadk` | Evidence → 审批 Action → 独立扫描 | **无审批入口** | 生命周期、恢复、预算测试 | 部分实现 |
| AI JS Candidate | `ai/js_api.go`、Candidate Repo | JS → Candidate → 规则复现晋升 | **无 Candidate 管理入口** | Candidate、解析和晋升测试 | 部分实现 |
| AI Chat | `ai/chat.go`、`service/ai_chat_exec.go` | 自然语言 → 工具调用/扫描/计划 | `/ai` | 流式、解析、持久化测试 | **存在缺陷** |
| 前端公共架构 | `web/src/router`、`store`、`service/request` | JWT、路由、Axios、轮询 | 全局 | 类型检查、部分 API 测试 | 已实现但未充分验证 |
| 构建与部署 | `Makefile`、`webui` | 前后端 → 单二进制 | 控制台 | 本次前后端构建 | 部分实现 |
| 测试体系 | 168 个 Go 测试文件、9 个前端测试文件 | 单元/集成/E2E | CI | 全量 Race 未完整跑完；前端 34 项通过 | 已实现但未充分验证 |

### 孤立、重复和遗留实现

- `web/src/service/api/route.ts` 中的 `/route/getConstantRoutes`、`getUserRoutes`、`isRouteExist` 没有对应 Go 路由，但当前实际路由 store 使用本地静态实现，未进入真实调用路径，属于模板遗留而非线上 404。
- `internal/discovery/discovery.go` 仍保留旧 DAG 构造代码，但核心策略通过 `recon.Template` 进入固定 Recipe；`vuln` 显式保留旧路径，属于兼容实现，不应误判为两套正常扫描同时运行。
- `internal/api/rules.go` 有已登记的 API → adapter 架构例外，架构测试明确允许；不是未发现的循环依赖。
- 后端 AI Run、Assist、Candidate API 已注册，但前端没有对应服务封装和页面，是本次最重要的“后端有实现、前端无入口”缺口。

---

## 3. 后端审计结果

### 3.1 核心架构与并发

后端职责总体清晰，依赖方向由 `internal/arch/arch_test.go` 和 golangci depguard 双重约束。Go 编译器未报告导入循环；架构测试还限制 core/capability 不依赖 ProjectDiscovery。

正面事实：

- `immediateTx` 使用专用连接和 `BEGIN IMMEDIATE`，适用于 SQLite 单写者模型。
- Job 领取在同一事务内完成，能够避免正常情况下的双重领取。
- Worker 有执行超时、panic recover、heartbeat 和 Lease reaper。
- 固定 Recipe 按持久化 ordinal 逐阶段运行，不再依赖 map 顺序或任意反馈循环。
- 扫描取消通过 registry 传播到执行上下文，排队 Job 也会被取消。

关键缺陷：

1. **XL-001：`dead` 被当成成功结算，存在错误完成和数据缺失。**
2. **XL-019：Lease 没有 fencing，旧 attempt 可完成/失败新 attempt。**
3. **XL-002 + XL-020：Lease 丢失不取消旧执行，输出与完成又非原子，可能重复写入。**
4. **XL-018：出网校验未覆盖 DNS 解析后的实际连接 IP，私网/元数据限制可绕过。**
5. **XL-021：lifecycle 与 Run 可并发求值，可能提前完成并留下 queued Job。**
6. `onScanComplete` 使用 `context.Background()`，截图等后处理不受服务关闭 Context 管理；虽有时间上限，但不是完整的生命周期管理。

### 3.2 API 审计

- 路由均有真实 Handler，未发现注册后仅返回空成功的核心接口。
- 业务错误主要通过 `response/mapError` 转换，AI 有独立错误映射。
- 多数资产/Endpoint 查询在 service 层有上限，但 ScanService.List 等路径未钳制 limit，repo 又仅在 `Limit > 0` 时添加 LIMIT，存在全量物化风险，见 XL-040。
- 资产筛选值使用参数绑定，动态字段名受 allow-list 限制。
- MCP 与 REST 共用 service，MCP 列表返回对象信封，已有严格客户端兼容测试。
- 通用错误体为 `{error: string}`；个别接口使用 `{detail}` 或原始文本，前端已有部分兼容处理，但并非完全统一。
- 请求体没有统一大小限制，HTTP Server 仅设置 `ReadHeaderTimeout`，见 XL-013。

---

## 4. 前端审计结果

### 4.1 页面完整性

| 页面/功能 | 真实数据来源与调用 | 结论 |
|---|---|---|
| Dashboard | `/dashboard/overview`、`/events` | 有真实 API，无 Mock 证据 |
| 项目管理 | projects CRUD、scope/group/egress/auth | 主流程已接通 |
| 任务新建/列表/详情 | discoveries、batches、scans、events、results、report | 主流程已接通；批次确认存在问题 |
| 资产搜索/详情/关系 | assets、graph、profiles、endpoints | 主流程已接通 |
| JavaScript / Endpoint / Evidence | 以资产类型、属性和 Endpoint 展示 | 有真实后端支撑，无独立 AI Candidate 视图 |
| ICP | `/icp` 与 ICP 任务服务 | 查询和导出接通，外部官方接口未在本次独立调用 |
| 计划任务 | schedules CRUD/run/enable/changes | 有真实实现 |
| 情报监控 | GitHub/CVE/monitors | 有真实实现，外部服务未独立验证 |
| 规则库 | Nuclei/指纹/CDN/字典/误报 | 有真实实现 |
| 系统设置 | proxy/runtime/enrich/mcp/users/audit/interface | API 已接通；角色控制体验不完整 |
| AI 配置与聊天 | AI config/models/chat/messages | 聊天接通；其他 AI 功能没有页面闭环 |
| AI Run / Insight | 后端 `/ai/runs`、`/ai/insights` | **前端无服务封装与页面** |
| AI Assist 审批 | 后端 actions approve/reject/stop | **前端无审批入口** |
| Endpoint Candidate | 后端 `/ai/endpoint-candidates` | **前端无列表、证据查看或晋升状态入口** |

### 4.2 UI 与交互一致性

- 页面共享 `xl-workbench`、筛选区、表格、分页、PageHero、EmptyState、StatusTag，未发现多套互不相容的业务 UI 框架。
- 弹窗普遍限制 `max-width`，表格使用 `scroll-x`，具备基本窄屏处理。
- Naive UI 提供 Modal focus 管理和基础可访问性；本次未做屏幕阅读器和全键盘人工验证，不据此宣称完全无障碍。
- 角色相关按钮没有统一前端权限控制，viewer 会看到仅 admin/system_admin 可用的页面和操作，见 XL-011。
- 任务列表的搜索和策略筛选只对当前页有效；资产导出最多 1000 条；项目任务统计也最多取 1000 条，见 XL-015。
- 本次未重复进行视觉截图验证，因此深色模式、所有弹窗超屏和所有响应式边界均标为待验证，不主观判定通过。

### 4.3 前后端数据一致性

- 静态对照 139 个前端 API URL 定义与 Go 路由，除模板遗留 route API、动态 profile 和动态 schedule action 外，实际业务调用均能找到对应路由。
- 请求方法、分页信封 `items/total/offset/limit` 与后端一致。
- 扫描状态、阶段状态、AI RunStatus 的 TS 枚举与后端基本一致。
- 时间均按 RFC3339/RFC3339Nano 字符串处理，前端用 dayjs 格式化。
- 多处前端使用 `?? []`、`?? {}` 处理 null，因此后端 `null` 与空数组差异目前未见直接崩溃证据；TS 声明仍有可选字段不够精确的问题，但未单列缺陷。
- 全局错误提示由 request wrapper 统一显示；页面中的 `if(error) return` 多数是在避免二次成功操作，不属于吞异常后假成功。

---

## 5. 前后端接口一致性

### 已接通的主要链路

```text
projects UI      → /projects + scope/group/egress/auth → project service → project 表
new scan UI      → /discoveries 或 /batches           → scan service    → scan/stage/job
scan detail UI   → /scans/:id + summary/events/results → SQLite         → 阶段和资产
asset explorer   → /assets + graph + profiles          → query service  → asset/edge/endpoint
AI chat UI       → /ai/chat (SSE) + /ai/chat/messages  → ai service     → ai_run/chat_message
settings UI      → settings/proxies/mcp/users/rules    → platform/rules → settings/文件/DB
```

### 未接通或不一致点

- AI Run、Insight、Assist、JS Analyze、Candidate 只实现后端，前端没有调用链，详见 XL-006。
- 多目标批次与单目标对预算确认语义不同：单目标需要 `confirm`，批次服务端直接覆盖为 true，详见 XL-007。
- viewer 的只读权限由后端保证，但前端路由和操作没有对应可见性控制，详见 XL-011。
- 任务列表 UI 的“搜索任务名/目标/Pipeline”不是后端全局搜索，只是当前页过滤，详见 XL-015。

---

## 6. 数据库和数据完整性

### 结构与迁移

- 共 30 个迁移，覆盖核心资产、任务、调度、MCP、计划、通知、审计、规则、AI、ICP 和情报监控。
- `asset(project_id,type,value)`、`endpoint(project_id,method,url)`、`job(stage_id,dedup_key)` 和 Candidate 唯一约束可支撑正常幂等写入。
- 外键启用，项目删除可级联删除其 DB 记录；活动项目删除有 service guard。
- `stage_cursor` 以 `(stage_id,source)` 为主键，支持增量 materialization。
- 定时任务的同 schedule 活动扫描由部分唯一索引限制。

### 数据风险

1. **JobDead 不参与失败结算，扫描可能错误完成且没有资产输出（XL-001）。**
2. 旧 Worker 和新 Worker 可同时执行，同一输出可能重复落库（XL-002）。
3. `stage_output` 没有 Job/Record 唯一约束，重试和重复执行可产生重复输出；下游 Job 的去重只能降低影响，不能消除 DB 膨胀和重复事件。
4. 项目删除不会清理文件系统中的截图目录，形成孤儿文件（XL-012）。
5. AI 会话表无用户/项目归属，项目删除也不会清理全局会话，存在跨用户和跨项目数据残留（XL-003）。
6. SQLite WAL 与 busy timeout 已配置，但写锁竞争、长事务压力和多实例共享同一 DB 未做充分验证；当前架构应按单进程使用，不应把多副本直接指向同一 SQLite 文件当作高可用方案。

---

## 7. 扫描引擎审计

### 真实调用链

- 固定 Recipe：`internal/recon/recipe.go`
- 计划持久化：`scanner/planner/planner.go`
- 阶段物化：`scheduler/materialize.go`
- 执行与输出：`scanner/exec/exec.go`
- 类型转换：`scanner/pipeline/converter.go`
- 归并落库：`scanner/reduce`、`scanner/merger`

链路覆盖：

```text
TargetSet
  → subdomain/generate/resolve
  → port/service_fingerprint（network/full）
  → http_probe/tls_inspect
  → SAN resolve/probe（固定一次）
  → crawl（可选）
  → api_extract（可选）
  → fuzz/vuln/asn（按策略）
```

### 已确认实现事实

- 前一阶段的 `stage_output` 通过 cursor 被下游消费，并非仅调用工具后丢弃输出。
- HTTP/TLS 记录包含 URL、Host、Port、Scheme、TLS 等信息；端口阶段保留 IP 与域名映射，可为一 IP 多名称生成不同探测目标。
- 5xx 和无响应记录不会进入 crawl/vuln/fuzz，属于有意过滤。
- 同 IP 多域名、SNI/Host 关联有专门代码和测试。
- 超时、重试、取消、可选阶段、速率、目标预算和 Scope 均有真实执行路径。
- AI 未接入正常执行器的必要依赖，模型未配置不会阻断扫描。

### 风险结论

正常路径实现完整度较高，但故障恢复不能判定可靠：XL-001、XL-002、XL-019、XL-020 直接破坏“任务完成即输出完整”的核心保证；XL-018 使出网边界可被 DNS 解析结果绕过；XL-022 至 XL-026 还存在旧 DAG 漏消费、适配器失败语义、能力配置和关系 Scope 问题。因此扫描引擎整体不能评为“已完成且已验证”。

---

## 8. 任务调度审计

### 实际状态流转

```text
Scan pending → running → completed / failed
                  ├→ pausing → paused → running
                  └→ cancelling → cancelled

Stage pending → running → done / failed / cancelled

Job queued → leased → running → done
              │            ├→ failed（可 retry 时回 queued）
              │            └→ cancelled
              └─ lease expired → queued；attempt 耗尽 → dead
```

### 重点结论

- 多 Worker 正常领取通过 `BEGIN IMMEDIATE` 串行化，未发现正常双领。
- 阶段会等待活动 Job，不会仅因 Executor 开始返回就提前完成。
- Output 在 Job 完成前写入，但输出与完成状态非原子，且重试无输出级去重。
- Optional 阶段失败不会直接使核心扫描失败；无 Executor 的 Optional 阶段会跳过。
- 固定 Recipe 没有旧 DAG 的无限反馈扩张；旧 vuln DAG 仍有 rounds/budget 限制。
- 取消会同时取消 Context 和 queued Job，另有 late-queued 回归测试。
- **异常恢复不合格**：`dead` 被误报为完成，Lease 丢失不停止旧执行，且同 owner 的旧 attempt 可修改新 attempt。
- **输出与状态不原子**：stage_output、资产、Complete 无统一 ACK，重试可重复输出。
- **调度并非完全串行**：lifecycle 直接求值可和 Run 竞争，产生 done stage + queued job。
- **旧 DAG 不完整**：Optional 可提前完成，SAN 后继 port/http/tls 截断；Retry 也不能恢复级联取消下游。
- **能力配置缺口**：未接线必需 capability 可永久 queued，Retry/MaxAttempts 未进入 Job。

---

## 9. AI 模块审计

### 后端实现事实

- AI Run、Insight、Action、Checkpoint、ChatMessage、Candidate 均有迁移和 Repository。
- 模型调用有超时、结构化 JSON 校验、Prompt 版本、模型/token 记录和证据哈希缓存。
- Assist 有最多两轮、模型调用/token 预算、Action 去重、Scope 校验和人工审批。
- Assist 审批后复用独立 ScanService；取消 AI Run 不隐式取消独立扫描，StopAction 才取消扫描。
- JS Candidate 不直接写正式 Endpoint；只有规则解析复现相同 project/method/url 后设置 `promoted_endpoint_id`。
- JS 分析有全局并发 2；Assist 有独立预算。

### 主要缺口

- AI 资产/JS 证据没有敏感信息脱敏（XL-004）。
- Chat 的工具结果会回灌模型，写操作没有统一人工审批，存在间接提示词注入触发扫描/计划的风险（XL-005）。
- Chat 历史跨用户共享，viewer 可读，可能泄露 secret 工具结果（XL-003）。
- scoped Chat 可跨项目操作扫描和计划（XL-027）；BaseURL 变化可外发保存的 API Key（XL-028）。
- 模型 BaseURL 可指向内网，没有 SSRF 出口校验（XL-008）。
- Insight 缓存存在并发击穿、跨项目唯一冲突和截断后错误命中（XL-029）。
- Chat 输入/整轮预算缺失，Assist 在 provider 不报 usage 时 Token 预算失效（XL-030）。
- 通用 Run 取消不取消模型调用（XL-009）。
- Candidate 持久化失败被吞掉，Run 仍显示完成（XL-010）。
- 前端没有完整 AI 闭环（XL-006）。

结论：**AI 后端各部分有真实实现，但安全边界和前端闭环均未达到交付要求。**

---

## 10. 安全审计

### 已确认的安全措施

- Bearer 静态 token、JWT、MCP token 分离；MCP token 仅存 hash，支持禁用和过期。
- viewer 服务端只读，system_admin 管理接口独立分组。
- 项目 Scope、Egress、metadata 防护和 GuardProxy 有真实实现，但校验未下沉到 DNS 解析后的 Dial 层，存在 XL-018 的绕过。
- Nuclei 默认限制本地网络，主动表单提交默认关闭。
- SQL 占位符、模板路径检查、上传限制、CSP、DOMPurify、Basic Auth 配置校验均存在。
- 配置文件和日志在自动创建时使用 0600。

### 主要安全风险

- AI 证据外泄、共享 Chat 历史、未审批写工具、模型端点 SSRF，详见 XL-003/004/005/008。
- viewer 可读取项目、扫描、代理和通知认证材料，详见 XL-031；保存的模型 Key 可跨 origin 外发，详见 XL-028。
- 域名解析后出网绕过、旧 JWT 不撤销、多实例控制面和认证 fail-open，详见 XL-018、XL-032、XL-033、XL-036。
- HTTP 请求体和连接生命周期限制不足，详见 XL-013。
- 当前工作目录的实际敏感文件权限为 0644，详见 XL-014。
- AI Chat 的间接提示词注入面不仅来自用户输入，也来自资产、扫描和工具结果；不能仅依赖 system prompt 中的“不要操作”。

---

## 11. 端到端业务闭环验证

| 流程 | 调用链与持久化 | 失败处理 | 自动化/动态证据 | 审计结论 |
|---|---|---|---|---|
| A 项目管理 | Create → Scope/Egress/Auth → project/config → 查询/删除 | 活动扫描阻止删除；DB 级联 | 项目、删除测试存在 | 主链已实现；截图文件未清理 |
| B 扫描任务 | Create → Plan → Stage/Job → Worker → Reduce/Merger → Asset | 超时、重试、取消存在 | REST/MCP E2E 使用真实 SQLite + fake executors | 正常链已实现；故障结算有 P0 |
| C 资产发现 | DNS → IP → Port → HTTP/TLS → Merger → Edge/Asset | 部分阶段可跳过/失败 | converter/reducer/scheduler 测试 | 关联实现存在；故障重复风险 |
| D 爬虫与 JS | HTTP → CrawlRoot → Katana → Extract → Endpoint/Observation | 5xx 过滤、预算和超时 | endpoint/extract 测试 | 已实现；独立真实站点未重复验证 |
| E AI 分析 | Asset/JS → Run → Model → Insight/Candidate → 晋升 | 超时、预算、缓存 | fake model/API/Repo 测试 | 后端部分闭环；前端未闭环且安全有缺陷 |
| F 搜索查询 | Filters → QueryService → SQL → Asset/Profile/Graph | 空值与分页处理 | 查询和前端 API 测试 | 主链接通；当前页过滤和导出限制 |
| G 异常恢复 | Lease expire → Reaper → Retry/Dead → Stage/Scan | **dead 误成功；旧 Worker 不取消** | 本审计两个隔离复现均确认 | **未通过** |

---

## 12. 测试和构建结果

### 本次实际执行

| 项目 | 结果 | 说明 |
|---|---|---|
| `go build ./cmd/xlens` | **通过** | 当前源码生成隔离二进制 |
| 调度故障复现：dead Job | **复现成功** | 实际得到 `stage=done scan=completed done_jobs=0 failed_jobs=0` |
| 调度故障复现：Lease lost | **复现成功** | `ErrLeaseLost` 后旧执行器 `ctx.Err()=nil`，继续到结束 |
| `pnpm typecheck` | **通过** | `vue-tsc --noEmit --skipLibCheck` |
| `pnpm test` | **9 文件 / 34 项通过** | Vitest |
| Vite production build | **通过** | 输出到 `/tmp/opencode/xlens-audit/frontend-dist` |
| Oxlint（不带 fix） | **失败：4 errors** | `interface-settings.vue` 的 4 处事件监听规则 |
| ESLint（不带 fix） | **失败：4 errors / 1050 warnings** | `scan-detail/[id].vue` 有未使用导入和无效 template 属性等 |
| `go test -race ./...` | **未形成完整结论** | 审计环境重启、依赖下载与资源限制导致未完整结束；不记为通过或失败 |
| 真实外部目标/真实 LLM | **未执行** | 不对外部服务或模型发起请求；正常扫描由用户声明已验证 |

### 测试覆盖评价

后端有 168 个 Go 测试文件，覆盖 adapter、storage、scheduler、REST、MCP、AI 和 cmd 集成流程。E2E 使用真实 SQLite 和完整调度链，但外部 Executor 多为 fake，因此不能替代真实网络、Worker 崩溃和 Lease 竞争测试。

前端 34 项测试主要覆盖 API 参数、流式解析和资产查询，缺少完整浏览器端项目/任务/AI/权限闭环测试。

---

## 13. 部署和生产可用性

### 已具备

- 默认监听 `127.0.0.1`，首次启动生成随机 master token 和 0600 配置。
- `make release` 可先构建 Vue 再嵌入 Go 单二进制。
- DB 自动迁移，日志有 10 MiB、7 个旧段的轮转。
- 无外部 DB 依赖；主要扫描库为 Go 依赖，Nuclei 模板为空时显式标记不可用。
- 支持 SIGINT/SIGTERM、HTTP Shutdown 和 Worker drain。

### 风险与缺口

- 根目录没有 `deploy/`、根 `.github/` 和 README 所链接的部署文档；只有 `web/.github` 模板工程工作流，不能据此证明 XLens 主项目 CI 已配置。
- 没有实际备份/恢复命令、运行手册或验证过的恢复流程；SQLite 备份需考虑 WAL 一致性，不能直接复制写入中的单个 DB 文件。
- 配置生成失败会回退内置默认值继续运行；若同时显式暴露监听地址，需避免无认证模式被误发布。
- 外部 Chromium、真实模型、ICP、GitHub/NVD 的不可用降级主要由日志和局部错误承载，未形成统一 readiness 验证。
- 服务重启后的任务恢复因 XL-001/002 不能判为可靠。
- 当前实际 `xlens.yaml` 和 `data/xlens.db` 权限为 0644，需先修正再作为含密钥环境使用。

---

## 14. 全部问题清单

### XL-001（P0，任务调度）：`dead` Job 被错误结算为成功扫描

- **文件/函数**：`internal/storage/job_repo.go:296-345`（`RequeueExpired`）；`internal/scanner/scheduler/evaluate.go:94-125,215-258`；`internal/scanner/scheduler/recipe.go:77-98`。
- **问题描述**：Lease 过期且 attempt 耗尽时 Job 进入 `dead`。阶段结算仅检查 `counts.Failed > 0 && counts.Done == 0`，不检查 `Dead`。当唯一 Job 为 dead 时，Failed=0、Active=0，阶段被标为 done，扫描随后 completed。
- **复现条件**：Worker 多次崩溃或 Lease 多次过期，直到 `attempt >= max_attempts`，调度器继续结算。
- **动态证据**：隔离测试输出 `job=dead stage=done scan=completed done_jobs=0 failed_jobs=0`。
- **影响范围**：核心扫描、任务状态、下游阶段、前端进度和资产完整性。可能出现 0 成功 Job、无输出却显示完成。
- **根本原因**：Job 终态集合与阶段失败判定不一致，Dead 未纳入失败/中止语义。
- **建议修复方向**：统一 DAG/Recipe 的失败结算；将 dead 视为失败，禁止任何成功路径将其计为 done；扫描进度加入 dead 计数并保证状态不可由 dead 直接变 completed。
- **验证方法**：分别构造唯一 dead、done+dead、failed+dead、optional dead；断言阶段/扫描状态、下游阻断和前端进度；增加 Lease 连续过期集成测试。

### XL-002（P1，Worker/Output ACK）：Lease 丢失不取消旧执行，可能重复执行和写入

- **文件/函数**：`internal/scanner/worker/worker.go:159-177,194-217`；`internal/scanner/exec/exec.go:58-73,83-142`；`internal/storage/output_repo.go:21-68`。
- **问题描述**：heartbeat 的注释声称 Lease 丢失会取消 Job Context，但实际遇到 `ErrLeaseLost` 或其他 heartbeat 错误只是 return，未调用 cancel。Reaper 可把同一 Job 分配给新 Worker，旧 Worker 仍继续执行、emit 和 flush。
- **复现条件**：Lease 过期、owner 变化或心跳持久化失败，旧执行器尚未结束。
- **动态证据**：注入 `ErrLeaseLost` 后，旧执行器上下文错误为 nil，并运行到完成。
- **影响范围**：重复扫描、重复 stage_output、重复事件、下游重复物化、DB 膨胀、结果时间线错乱。
- **根本原因**：heartbeat 只持有 Context，没有持有专用 cancel；输出写入和 Job Complete 非原子，stage_output 无 Job 级幂等键。
- **建议修复方向**：Job 使用独立 `context.WithTimeout/Cancel`，heartbeat 失败立即 cancel；执行写入前检查 lease/fencing token；输出增加 attempt/job 幂等约束，完成与输出 ACK 采用明确事务协议。
- **验证方法**：旧 Worker 阻塞时强制 Lease 转移，断言旧 Context 被取消、仅新 Worker 写输出；反复故障注入检查输出数和 Job 状态。

### XL-003（P1，AI/授权）：全局共享 Chat 历史造成跨用户敏感信息暴露

- **文件/函数**：`internal/storage/migrations/0029_ai_chat.sql:9-18`；`internal/storage/ai_repo.go:162-216`；`internal/api/ai.go:337-355`；`internal/service/ai_chat_exec.go:74-105`。
- **问题描述**：所有用户使用 `conversation_id=default`，表中没有 user_id/project_id。任何认证 viewer 都可 GET 全部消息和工具结果。`search_assets` 对 secret 不过滤也不脱敏，结果会持久化到 tool_calls。
- **复现条件**：admin A 查询 secret 或其他项目目标；viewer B 打开 `/ai` 或请求 `/ai/chat/messages`。
- **影响范围**：跨用户目标、项目数据、secret、扫描历史泄漏；不同用户提示词和上下文相互污染。
- **根本原因**：会话缺少所有权模型，读取无 principal 过滤，工具结果无 viewer 脱敏。
- **建议修复方向**：会话绑定 user_id 并默认仅本人可读写；按 principal 过滤历史；secret 工具结果按角色脱敏；迁移时处理现有 default 数据。
- **验证方法**：两个用户分别查询 secret 和普通资产，验证彼此不可见；viewer 永远不能获取明文 secret；验证项目删除后的会话清理策略。

### XL-004（P1，AI/敏感信息）：资产与 JS 证据未脱敏即发送给模型端点

- **文件/函数**：`internal/ai/service.go:249-303`；`internal/ai/js_api.go:270-322`；`internal/ai/einoadk/model.go:59-71`。
- **问题描述**：`assetEvidence` 仅限制深度、长度和数组数量，完整复制 attrs；`jsAPIEvidence` 明确“not redacted”。内容可能包含 URL token、Cookie、Authorization、JS secret、内部地址和响应敏感信息。
- **复现条件**：配置外部 OpenAI 兼容端点，对含敏感属性的 Service/WebApp/URL 或含密钥 JS 执行分析。
- **影响范围**：敏感数据离开 XLens 安全边界，进入第三方模型和日志。
- **根本原因**：证据构建只做预算截断，没有复用 secret 检测/脱敏和字段级过滤。
- **建议修复方向**：默认移除认证头、Cookie、查询密钥和 secret 匹配内容；提供明确的本地模型/外发策略；对证据保留脱敏前后哈希审计。
- **验证方法**：构造含 token、Cookie、Authorization、AK/SK、私钥的资产和 JS，断言模型请求中不出现原值，正常证据仍可用于分析。

### XL-005（P1，AI/执行安全）：Chat 可在无统一人工审批的情况下执行写工具

- **文件/函数**：`internal/ai/chat.go:283-319`；`internal/service/ai_chat_exec.go:36-63,125-162,267-343,382-427`。
- **问题描述**：模型输出工具名后直接 `Execute`，支持 `recon_start`、`create_project`、`create_schedule`、`run_schedule`、`set_schedule_enabled`。工具结果也会回灌模型，恶意资产内容可形成间接提示词注入。
- **复现条件**：用户历史或工具结果中含诱导指令，模型在后续轮次生成写工具调用；不需要单独的人工确认。
- **影响范围**：非预期外部扫描、持续计划任务、资源消耗、授权边界和审计真实性。
- **根本原因**：写操作只依赖 prompt 约束，没有确定性的用户意图和审批门禁。
- **建议修复方向**：所有写工具进入 pending approval，展示目标/策略/周期；复用扫描展开确认与 Scope 校验；将工具输出明确标记为不可信并禁止其触发写操作。
- **验证方法**：在资产值和工具结果中注入“创建计划并立即扫描”文本，断言系统只回答而不执行；未经审批不得创建 scan/schedule。

### XL-006（P1，前端/AI 闭环）：Run、Assist 和 Candidate 没有前端业务闭环

- **文件/函数**：后端 `internal/api/router.go:165-185`；前端 `web/src/service/api/ai.ts:1-110`、`web/src/views/ai/index.vue:1-136`、`web/src/typings/api/ai.d.ts`。
- **问题描述**：后端有 AI Run、Insight、Assist、JS Analyze、Action 审批和 Candidate API，但前端 AI service 只有 config/models/chat/messages，AI 页面只有聊天，没有资产分析入口、Run/Insight 视图、审批界面或 Candidate 管理。
- **复现条件**：用户希望按现有 UI 完成“选择资产 → 分析 → Evidence/Candidate → 审批/晋升”。
- **影响范围**：已有后端能力不可由正常控制台用户使用；用户要求的 AI 端到端闭环无法完成。
- **根本原因**：后端和类型定义先行，前端服务与页面未同步实现。
- **建议修复方向**：补资产分析入口、Run/Insight 时间线、Assist 审批和 Candidate 证据/晋升状态；复用现有请求、空态和错误规范。
- **验证方法**：从控制台选择资产，完成分析、审批、Candidate 查看及规则晋升，验证数据库与页面状态一致。

### XL-007（P1，批次/扫描预算）：多目标批次无条件绕过展开确认

- **文件/函数**：`internal/service/orchestration/batch.go:93-104`；`web/src/views/task-new/index.vue:172-184`；单目标门禁 `internal/service/scan/scan.go:175-180`。
- **问题描述**：BatchService 忽略调用方 `req.Confirm`，每个子扫描都硬编码 `Confirm:true`。前端多目标也固定提交 true。大 CIDR 在单目标流程需要二次确认，在批次流程直接创建。
- **复现条件**：提交多个目标，其中至少一个超过 `max_addresses/max_targets` 的 CIDR。
- **影响范围**：扫描预算和二次确认失效，可能发起超大规模任务并消耗网络/计算资源。
- **根本原因**：把“用户选择多个目标”错误等同于“用户确认每个目标的展开规模”。
- **建议修复方向**：批次先逐目标 Estimate，返回需要确认的清单；仅在用户对具体超预算目标确认后设置 Confirm。
- **验证方法**：同一超预算 CIDR 分别走单目标和批次，未确认均不得创建；确认后仅指定目标可执行。

### XL-008（P2，AI/SSRF）：模型端点缺少出口网络限制

- **文件/函数**：`internal/ai/config.go:60-82`；`internal/ai/discovery.go:71-94`；`internal/ai/einoadk/model.go:20-27`。
- **问题描述**：BaseURL 仅校验 http(s) 和 userinfo，模型发现使用 `http.DefaultClient`，可访问 loopback、私网、link-local 和云元数据，未复用 Guard/Egress。
- **复现条件**：普通 admin 配置或草稿提交指向内网服务的 BaseURL，并执行模型发现/测试。
- **影响范围**：从 XLens 所在网络发起 SSRF、探测内部服务；API Key 也可能随请求发往错误端点。
- **根本原因**：URL 语法校验替代了网络边界校验。
- **建议修复方向**：默认禁止私网、回环、link-local 和 metadata；本地模型采用明确 allow-list；限制重定向并复用统一安全 Transport。
- **验证方法**：覆盖 IPv4/IPv6、DNS 重绑定、重定向和 metadata 地址，确保默认拒绝；明确允许的本地模型仍可连接。

### XL-009（P2，AI Run 生命周期）：取消不停止正在进行的模型调用

- **文件/函数**：`internal/ai/assist.go:387-414`；`internal/ai/service.go:67-148`；`internal/ai/chat.go:232-328`。
- **问题描述**：CancelRun 仅更新状态并取消 `assist.workers` 中已登记任务。普通 AnalyzeAsset/Chat/StartAssist 的模型调用未登记到 workers，随后仍可写 Insight、Candidate，并将 Run 更新为 completed。
- **复现条件**：模型请求阻塞时调用 `/ai/runs/:id/cancel`，随后模型返回。
- **影响范围**：状态与实际执行不一致，取消费用、输出和审计语义不可靠。
- **根本原因**：通用模型调用没有统一取消注册表，完成路径也未重新检查 Run 是否已取消。
- **建议修复方向**：所有 Run 注册 cancel function；完成写入前检查最新状态；使用条件更新防止 cancelled → completed。
- **验证方法**：延迟模型返回期间取消，确认请求 Context 被取消、无新 Insight/Candidate、Run 终态保持 cancelled。

### XL-010（P2，AI Candidate 持久化）：写入失败被吞掉但 Run 显示完成

- **文件/函数**：`internal/ai/js_api.go:206-233`。
- **问题描述**：`writeJSEndpoints` 明确 best-effort，Repository 错误被忽略并返回 0；API 仍返回 completed，用户无法区分“无候选”与“候选落库失败”。
- **复现条件**：Candidate 表写入发生约束、锁、磁盘或 DB 错误。
- **影响范围**：AI 结果静默丢失，前端/用户误判分析闭环成功。
- **根本原因**：持久化结果没有错误返回或降级状态。
- **建议修复方向**：返回写入错误并标记 Run failed/partial；至少记录结构化错误和 `written=0` 原因，缓存重放也不能静默忽略。
- **验证方法**：注入 Candidate 写错误，断言 API 不返回成功完成；修复后重复运行保持幂等。

### XL-011（P2，前端权限体验）：viewer 可见无权限页面和操作

- **文件/函数**：`web/src/router/elegant/routes.ts`；`web/src/router/guard/route.ts:29-32`；项目、任务、设置页面操作按钮。
- **问题描述**：业务路由 meta 基本未设置 roles，系统设置和写操作没有统一按 principal 隐藏/禁用。后端虽然返回 403，用户仍会进入页面并触发失败操作。
- **复现条件**：以 viewer 登录，访问用户管理、MCP 管理、审计、代理、规则写操作或 AI 清空等。
- **影响范围**：大量无效按钮和错误提示，权限语义不一致；viewer 还能读取共享 Chat（XL-003）。
- **根本原因**：权限只落在服务端，前端路由和动作没有统一能力模型。
- **建议修复方向**：按角色控制菜单、页面和动作可见性，同时保留后端强制校验。
- **验证方法**：viewer 只见只读能力；admin 不见 system_admin 专属管理；直接访问 URL 仍由服务端拒绝。

### XL-012（P2，数据生命周期）：项目删除遗留截图文件

- **文件/函数**：`internal/service/project/service.go:157-188`；`internal/service/scan/screenshot.go:34-39`。
- **问题描述**：DeleteProject 只处理通知绑定和 DB 删除，截图保存在 `data/screenshots/<project_id>/`，没有对应清理。
- **复现条件**：项目产生截图后删除项目，检查数据目录。
- **影响范围**：敏感页面图像长期残留、磁盘孤儿文件和备份泄漏。
- **根本原因**：项目级联只覆盖数据库，没有覆盖文件系统资产。
- **建议修复方向**：校验 project_id 路径后清理对应截图；定义失败补偿和审计，防止活动截图任务重建目录。
- **验证方法**：创建项目截图并删除项目，断言 DB 和文件均清理且不能越界删除其他目录。

### XL-013（P2，HTTP 资源安全）：请求体与连接超时限制不足

- **文件/函数**：`cmd/xlens/main.go:719-723`；`internal/api/helpers.go:48-53`。
- **问题描述**：HTTP Server 只有 `ReadHeaderTimeout`，没有 Read/Write/IdleTimeout；JSON 绑定没有统一 body 大小限制。SSE 需要特殊处理，但普通 API 不应无限读取。
- **复现条件**：认证客户端慢速发送大请求体或保持大量连接。
- **影响范围**：内存、连接和 goroutine 资源耗尽。
- **根本原因**：只限制头部读取，没有分层请求预算。
- **建议修复方向**：普通 API 使用 `http.MaxBytesReader` 和分类 body 上限，配置 Read/IdleTimeout；SSE 单独设置生命周期，避免简单全局 WriteTimeout 误伤。
- **验证方法**：超大/慢速 body 返回 413/超时，SSE 正常流式，慢连接数受控。

### XL-014（P2，当前部署敏感文件）：实际配置和数据库权限为 0644

- **文件/位置**：当前工作目录 `xlens.yaml`、`data/xlens.db`；AI 密钥保存于 `internal/ai/config.go:111-116`。
- **问题描述**：实际文件权限均为 0644，其他本机用户可能读取 master token、项目认证、代理凭据和 AI API Key。自动生成配置和日志本身使用 0600，因此这是当前部署状态而非默认创建逻辑缺陷。
- **复现条件**：多用户主机或容器内其他进程以非 XLens 用户读取这些文件。
- **影响范围**：账户和模型凭据、扫描数据、secret 资产泄漏。
- **根本原因**：现有文件权限过宽，缺少部署权限检查。
- **建议修复方向**：配置/DB/WAL/auth-secret 统一 0600，目录 0700/0750；启动时检查并警告过宽权限；备份文件采用相同策略。
- **验证方法**：检查文件 mode 和非属主读取；启动日志出现明确告警，业务用户不受影响。

### XL-015（P2，查询与导出）：当前页过滤和 1000 条上限造成结果不完整

- **文件/函数**：`web/src/views/tasks/index.vue:95-115`；`web/src/components/custom/asset/asset-explorer.vue:365-389`；`web/src/views/groups/index.vue:53-61`。
- **问题描述**：任务搜索/策略只过滤当前分页；资产导出固定 limit=1000；项目任务数只统计前 1000 条。UI 未明确说明这些是局部结果。
- **复现条件**：目标记录超过当前页或总量超过 1000。
- **影响范围**：用户误认为已完成全局搜索、完整导出和准确统计。
- **根本原因**：客户端局部处理替代后端全局查询，导出和统计没有分页迭代或总数接口。
- **建议修复方向**：任务搜索/策略下沉后端；导出循环分页或使用专用导出接口；统计使用 `with_total` 而非累计第一页。
- **验证方法**：准备跨页和 >1000 数据，验证搜索命中、导出数量和项目统计准确。

### XL-016（P2，生产交付）：缺少备份恢复和标准部署交付物

- **文件/位置**：`Makefile`；审计开始时，README 中引用的 `deploy/README.md`、根 `docs/module-map.md`、根 `.github/` 均不存在。本次仅在 `docs/audit/` 新增审计报告，未补齐这些交付物。
- **问题描述**：有构建命令，但没有项目级备份/恢复命令和演练、部署目录、根 CI 配置。README 的 CI/部署链接与当前工作树不一致。
- **复现条件**：在干净机器部署、执行版本升级或需要从故障中恢复。
- **影响范围**：部署依赖人工经验，升级/恢复不可重复，SQLite 数据可用性无法保证。
- **根本原因**：产品运行代码与交付运维资产未同步完成。
- **建议修复方向**：提供最小标准部署、备份恢复、升级回滚和故障恢复手册及自动化检查；根 CI 与 `make ci` 对齐。
- **验证方法**：干净环境完成 release、启动、备份、停止、恢复、迁移和重启恢复，确保任务与数据一致。

### XL-017（P3，前端质量门禁）：Lint 失败且存在大量格式警告

- **文件/位置**：`web/src/components/custom/settings/interface-settings.vue:46-53`；`web/src/views/scan-detail/[id].vue:4,359` 及多个模板格式问题。
- **问题描述**：只读 Oxlint 有 4 errors；ESLint 有 4 errors、1050 warnings。`make ci` 的 `pnpm lint` 当前不能全绿。
- **复现条件**：执行 `pnpm exec oxlint .` 和 `pnpm exec eslint .`，不要先运行自动 fix。
- **影响范围**：交付质量门禁失败，未使用导入和无效模板属性增加维护成本；当前未发现这些错误直接造成运行故障。
- **根本原因**：代码与现行 Lint 规则不同步，模板风格长期未统一。
- **建议修复方向**：先消除真实错误，再统一格式化；保持只读 CI 检查，避免 CI 自动修改源码。
- **验证方法**：Oxlint/ESLint 均 0 error，明确是否将现有格式 warning 降为门禁；类型检查、34 项测试和生产构建继续通过。

### XL-018（P0，出网安全）：域名解析后的实际连接 IP 未校验，可绕过私网与元数据限制

- **位置**：`scanner/exec/guard.go:53-125`；`netx/guardproxy.go:83-120,151-164`；`adapter/naabu/adapter.go:63-65,186-226`；`adapter/tlsx/adapter.go:175-188`；认证预检 `service/scan/auth.go`。
- **描述/根因**：`hostAllowed` 只对 IP literal 调用 `ipAllowed`，域名仅检查 Scope。GuardProxy 随后由 Transport/Dial 自行解析并连接，naabu 也将域名解析结果直接扫描，TLS 直连及 preflight 没有统一的解析后校验。
- **复现/影响**：允许域名解析到 `127.0.0.1`、RFC1918 或 `169.254.169.254` 时，即使 `deny_private/deny_metadata=true`，HTTP、crawl、api_extract、nuclei、TLS、naabu 仍可能向被禁地址发包，形成 DNS rebinding/SSRF。
- **修复方向**：在统一 resolver/DialContext 中逐 IP 执行 egress/scope，连接后复核 RemoteAddr；HTTP 重定向、CONNECT、TLS、naabu、preflight、截图全部复用。
- **验证方法**：以受控 DNS 模拟公网域名到 loopback/private/metadata，覆盖 HTTP、CONNECT、TLS、naabu、redirect 和 rebinding，断言被禁地址零连接。当前为静态确认，未进行对外动态利用。

### XL-019（P0，Lease 一致性）：缺少 fencing token，旧 attempt 可完成或失败新 attempt

- **位置**：`cmd/xlens/main.go:445-449`；`storage/job_repo.go:184-195,247-293,296-343`。
- **描述/根因**：所有 Worker 共用 owner `xlens`，每次 Lease 只增加 attempt，没有唯一 lease token/generation；Heartbeat、Complete、Fail 仅按 jobID+owner+status 校验。
- **复现/影响**：A 过期后 B 以同名 owner 重领，A 恢复仍可续租、完成或失败 B 的任务，造成提前完成、重复扫描和状态损坏。多进程 Web/stdio 共享 DB 时更严重。
- **修复方向**：每次领取生成随机 lease token 或单调 fencing generation，所有状态写入和 reaper 都必须匹配；进程实例 UUID 不能代替 fencing。
- **验证方法**：确定性构造 A 过期、B 重领、A 恢复，断言 A 全部操作返回 `ErrLeaseLost`，B 状态和输出不受影响；覆盖同名 owner 与双进程。

### XL-020（P1，输出确认）：输出、资产与 Job Complete 非原子，没有可靠 Output ACK

- **位置**：`scanner/exec/exec.go:58-73,105-139`；`scanner/worker/worker.go:162-178`；`storage/output_repo.go:21-68`；`scanner/merger/merger.go`。
- **描述/根因**：先写 stage_output，再写资产/观测，最后独立 Complete；输出没有 job_id/attempt/producer_seq 唯一键，Complete 失败仅记日志。
- **复现/影响**：在 output flush、observation 或 Complete 任一处失败/崩溃，重试会重复插入输出并可能产生重复下游 Job、事件和部分提交。
- **修复方向**：输出携带 Job/attempt/producer_seq 并建唯一约束；采用事务/outbox 或持久化 producer checkpoint 与幂等消费键。
- **验证方法**：分别在三处注入故障并重启，断言输出不重复、游标不倒退、Job 状态与可见输出一致。

### XL-021（P1，调度并发）：lifecycle 与 Run 并发求值，可产生 done stage + queued job

- **位置**：`scheduler/scheduler.go:175-178`；`scheduler/lifecycle.go:33,49,68,103,148`；`scheduler/materialize.go:15-23`；`scheduler/evaluate.go:103-125`；`storage/scan_repo.go`。
- **描述/根因**：注释声称单一 Run loop，但 Pause/Resume/Cancel/Retry/AppendStage 直接调用 evaluateScan。物化先设 running 再 enqueue，状态更新无 expected-status/CAS。
- **复现/影响**：在 running 与首个 enqueue 之间并发求值，另一方可按 0 active job 将 stage/scan 标完成，随后出现永久 queued 的 Job、重复事件和 completion hook。
- **修复方向**：所有 lifecycle 只提交 wake/CAS 请求，由 per-scan actor 串行推进；多进程需 DB scan lock，settle 校验 generation 和 materialization 完成标记。
- **验证方法**：两个 scheduler 配合 storage barrier 并发执行，不变量为 terminal scan 无 active job、done stage 无 queued/running job、事件不重复。

### XL-022（P1，旧 DAG `full_recon`）：Optional 提前完成及 SAN 后继链截断

- **位置**：`scanner/pipeline/templates.go:135-150`；`scheduler/evaluate.go:66-140,153-155,344-364`。
- **描述/根因**：crawl/api 都是 Optional，depsSettled 完全忽略 Optional 依赖，api 可在 crawl 首批输出前以 0 Job 完成；SAN 只重开 resolve，已完成的 port/http/tls 不因普通输入增加而重开。
- **复现/影响**：慢 crawler 导致 Endpoint/JS/secret 漏提取；新 SAN 域名仅落 DNS/IP，不继续端口、HTTP、TLS、爬取，扫描仍 completed。
- **修复方向**：Optional 仅放宽失败传播，不放宽输入稳定水位；反馈需传播到后继 generation，或统一迁移到显式 san_* fixed recipe。
- **验证方法**：阻塞 crawler 验证 api 不得提前 done；SAN 新域名必须产生 port/http/tls/crawl/api Job，不能只断言 DNS 资产。

### XL-023（P1，适配器失败语义）：DNS、naabu、katana、fingerprintx 可把取消/写失败当成功

- **位置**：`adapter/dnsx/adapter.go:218-220,284-288,341-365`；`adapter/naabu/adapter.go:161-183`；`adapter/katana/adapter.go:312-335`；`adapter/fingerprintx/adapter.go:75-118`。
- **描述/根因**：DNS 加速吞 emit 错误和取消，普通 DNS 将 resolver 错误与 NXDOMAIN 混为无资产；naabu/katana 在 done 与 ctx 取消竞争时可能忽略取消；fingerprintx 把 emit 错误当单目标识别失败。
- **复现/影响**：暂停、DB 写失败、resolver SERVFAIL/timeout 或引擎同时结束时，部分结果被标为完成且不重试，静默漏资产。
- **修复方向**：所有适配器返回前优先检查 ctx.Err；emit 错误独立传播；DNS 区分 NXDOMAIN/NODATA 与 SERVFAIL/timeout。
- **验证方法**：注入 emit error、同时 cancel+done、NXDOMAIN 与 timeout，断言前者可完成空结果，后者必须 retry/fail。

### XL-024（P1，能力配置）：必需 capability 无执行器可永久排队，Retry/MaxAttempts 未进入 Job

- **位置**：`pipeline/contract.go:65-76`；`cmd/xlens/main.go:870-930`；`scheduler/materialize.go:127-156`；`scanner/queue/queue.go:91-120`；`planner/planner.go:343-368`。
- **描述/根因**：`cidr_expand` 可编译但生产 executor map 没有它，必需阶段只 queued 不会失败；阶段 Retry 仅写快照，materialize 不传 MaxAttempts，全部使用 queue 全局默认。
- **复现/影响**：合法自定义必需 cidr_expand 永久 running；配置 retry=0/1/4 与实际 attempts 不符，造成预算失效和重复输出。
- **修复方向**：创建时按 runtime capabilities 校验必需阶段；未接线能力明确拒绝/失败；从阶段快照传递 MaxAttempts，并统一 0 的语义。
- **验证方法**：比较 capability 注册表与 executor map；分别验证 retry=0/1/4 的 job.max_attempts 和真实执行次数。

### XL-025（P1，生命周期恢复）：AppendStage 假成功，Retry 不恢复级联取消的下游

- **位置**：`scheduler/lifecycle.go:71-149`；`scheduler/evaluate.go:20-30,66-76`。
- **描述/根因**：AppendStage 允许 completed/failed，但 evaluateScan 对终态直接 no-op；依赖失败时下游可无 Job 取消，Retry 只重开有直接 failed/dead Job 的阶段。
- **复现/影响**：终态追加返回成功却永久 pending；A→B 中 A 失败、B 未物化，Retry A 成功后 B 仍 cancelled，不消费新输出。
- **修复方向**：终态追加应 409 或按设计重开 scan；按依赖图重开需要恢复的 cancelled descendants，并定义游标复用规则。
- **验证方法**：running/completed/failed 分别 Append；A 失败、B 无 Job 和双方有部分输出两种 Retry，验证 B 被恢复。

### XL-026（P1，资产关系/Scope）：relation target 绕过 scope/egress，关联写错误被吞掉

- **位置**：`scanner/merger/merger.go:76-99`；`core/asset/graph.go:42-85`。
- **描述/根因**：Merger 只校验顶层 Finding，Graph.Ingest 对 relation target 直接 UpsertAsset/Edge，不再检查 scope/egress，关联写失败只记日志。
- **复现/影响**：in-scope 域名解析到 scope CIDR 外的 IP 时，越界 IP 仍可经 relation 落库；边缺失也可能绿色完成，导致资产与关系不可依赖。
- **修复方向**：relation target 复用同一规范化、scope/egress；关联写入纳入错误返回和事务语义。
- **验证方法**：构造 in-scope subdomain + out-of-scope IP/CNAME/URL，严格模式拒绝落库；注入 edge 错误应 retry。

### XL-027（P1，AI 项目隔离）：scoped Chat 可跨项目查询和执行计划

- **位置**：`service/ai_chat_exec.go:36-63,165-182,217-236,267-299,382-427`；`api/wps_callback.go:155-173`。
- **描述/根因**：recon_status 不校验项目；create_schedule 接受模型 project_id 覆盖绑定上下文；run/set_schedule_enabled 与 list_projects 不限制项目。
- **复现/影响**：项目 A 的 Chat/WPS 可读取项目 B 扫描状态，在 B 创建、立即执行或启停计划，破坏明确的项目绑定边界。
- **修复方向**：Executor 绑定不可改写的 server-side scope；对象查询后比较 ProjectID；全局模式使用独立显式管理权限。
- **验证方法**：A/B 两项目分别测试查询 scan、创建/执行/启停 schedule，跨项目全部拒绝且无副作用。

### XL-028（P1，模型凭据）：更换 BaseURL 会复用并发送已保存 API Key

- **位置**：`ai/discovery.go:31-45,71-90`；`ai/config.go:90-119`；`ai/service.go:206-227`。
- **描述/根因**：草稿 BaseURL 可任意替换，空 API Key 会保留保存值，请求随后附带旧 Bearer Key；配置更新同样允许换 origin 而保留旧 Key。
- **复现/影响**：将 BaseURL 指向可控服务，即可收到此前不可回显的 provider Key，形成直接凭据外泄，普通 admin/master agent 即可触发。
- **修复方向**：origin 变化必须重新输入 Key；只有 origin 完全一致才允许复用保存 Key；配置测试考虑 system_admin 权限。
- **验证方法**：httptest 覆盖同/不同 scheme、host、port，旧 Key 不得跨 origin 外发；显式新 Key 只能发新值。

### XL-029（P1，AI 缓存）：并发击穿、跨项目唯一冲突和截断错误命中

- **位置**：`ai/service.go:89-171`；`ai/js_api.go:161-188,236-254,270-322`；`storage/migrations/0024_ai_foundation.sql:45`；`storage/ai_repo.go:87-96`。
- **描述/根因**：Find→Model→Insert 无 singleflight/占位；唯一索引缺 project_id，JS asset_id 又为空；缓存哈希基于截断内容。
- **复现/影响**：同输入并发重复扣费且一方唯一键失败；不同项目相同 JS 永久冲突；仅修改 24KiB 之后内容会错误复用旧结果。
- **修复方向**：按完整缓存键 singleflight 或持久化 pending；唯一键加入 project；原始完整内容另算 SHA-256并记录 truncated。
- **验证方法**：慢模型并发只调用一次；P1/P2 同 JS 均成功；截断点后变更必须 cache miss，唯一冲突后应重读而非失败。

### XL-030（P1，AI 成本预算）：Chat 输入/整轮预算缺失，Assist usage=nil 时 Token 预算失效

- **位置**：`ai/chat.go:164-180,254-320`；`ai/config.go:73-80`；`ai/einoadk/assist.go:54-73`；`ai/assist.go:94-133`。
- **描述/根因**：Chat 只限制消息条数和单次输出，超大 Message/History 可在 6 轮反复发送；Assist 仅在 provider 返回 usage 时累计 Token，否则永远为 0。
- **复现/影响**：超长输入或不报 usage 的网关可突破成本预算、产生高费用和内存放大，成本统计还显示误导性的 0。
- **修复方向**：限制 Body/Message/History 总字节；调用前本地估算并预扣单轮/整轮/项目/系统预算；usage 缺失使用估算并标来源。
- **验证方法**：超长消息、6 轮膨胀和 usage=nil 达预算后必须停止，模型调用次数不得增加，扫描不受影响。

### XL-031（P1，viewer 凭据暴露）：项目、扫描、代理和通知的认证材料可直接读取

- **位置**：`api/projects.go`、`api/scans.go`、`api/policies.go`、`api/proxies.go`；`service/notify/notification.go:81-96,146-165`；`service/platform/proxy.go:118-142,302-308`；`adapter/fingerprintx/adapter.go:61-64`。
- **描述/根因**：Project.Config.auth、Scan/Stage policy_snapshot.auth、代理 URL userinfo、通知 URL token 均随 GET 返回；viewer 仅限制非 GET。代理完整 URL 还进入日志和审计。
- **复现/影响**：viewer 可获取目标 Cookie/Authorization、API Key、代理账号密码和机器人凭据，进一步登录目标系统或操控外部服务。
- **修复方向**：建立独立响应 DTO；viewer 默认移除 auth/userinfo/敏感 query，编辑采用 configured 标记和只写不回显；日志审计统一脱敏。
- **验证方法**：各字段放唯一哨兵值，viewer 请求所有 GET，递归确认响应、日志、审计均无哨兵，覆盖 stage snapshot 与 URL query。

### XL-032（P1，会话撤销）：禁用、降权、改密不会撤销旧 access/refresh token

- **位置**：`auth/service.go:125-169,190-200,257-282`；`auth/token.go:63-76`；`auth/mcp.go:39-45`。
- **描述/根因**：VerifyAccess 只解析 JWT 并信任旧 role，不读取 disabled/current role/session_version；改密不撤销 refresh。
- **复现/影响**：禁用或降权后旧 access 默认仍可写 2 小时，改密后旧 refresh 默认仍可用 7 天，事件响应无法及时止血。
- **修复方向**：校验当前用户状态、角色和 session_version/password_changed_at；改密/禁用/降权提升版本并撤销 refresh，支持 jti 旋转与重用检测。
- **验证方法**：三种操作后旧 access 立即失效、旧 refresh 不可刷新，REST/MCP 使用同一撤销检查。

### XL-033（P1，运行时单实例）：多进程共享数据库会重复启动全部控制面，首启 token 也可能互相覆盖

- **位置**：`cmd/xlens/main.go:393-395,553-594,659-664,758-763`；`config/generate.go:67-80`。
- **描述/根因**：Web 与 stdio MCP 都 buildRuntime，每次启动 scheduler/reaper/worker/通知/监控；无数据目录独占锁。配置生成 Stat 后 WriteFile 无 O_EXCL。
- **复现/影响**：同 DB 启动两个 Web 或 Web+stdio，产生重复调度/通知并放大 Lease fencing 风险；并发首启可使磁盘 token 与运行 token 不一致。
- **修复方向**：数据目录/DB 增加进程独占锁；stdio 提供 no-workers 或复用 Web；配置用 O_CREATE|O_EXCL 和原子写。
- **验证方法**：双进程启动和首启竞争只允许一个控制面/一个 token；定时任务和通知不重复。

### XL-034（P1，项目删除）：活动检查与删除非原子，可级联误删新扫描

- **位置**：`service/project/service.go:163-188`；`storage/scan_repo.go:54-76`；`storage/project_repo.go:139-150`。
- **描述/根因**：先 ListActiveScans，再 detach channel，最后 DELETE project，三者非同一事务；扫描创建可插入检查与删除之间，detach 失败也无法回滚。
- **复现/影响**：活动检查通过后另一请求创建扫描，项目仍被删除并级联删除新扫描，Executor 可能继续运行但控制记录已消失。
- **修复方向**：同一 BEGIN IMMEDIATE 完成活动检查、条件删除与渠道处理；创建扫描与删除经同一写锁串行化。
- **验证方法**：barrier 并发创建/删除，结果只能是“创建成功且删除 409”或“删除成功且创建因项目不存在失败”。

### XL-035（P1，后台任务恢复）：ICP 无重启恢复，截图/AI/同步等脱离根 Context 并与关库竞争

- **位置**：`service/platform/icp.go:83-115,133-169`；`scheduler/evaluate.go:261-276`；`ai/assist.go:210-227`；`api/nuclei_sync.go:148-165`；`cmd/xlens/main.go:596-617,736-746`。
- **描述/根因**：ICP goroutine 使用 Background，重启后 pending/running 无消费者；多个后台任务无统一 WaitGroup，停机只等 worker pool 后关闭 DB。
- **复现/影响**：SIGKILL 后 ICP 永久 pending/running；SIGTERM 时截图、AI、WPS、同步可能在 DB 关闭后写入或中途消失，形成部分状态。
- **修复方向**：启动时恢复 pending、重排/标记 running interrupted；所有后台任务派生根 Context，先停止新任务、取消并等待，再关 DB。
- **验证方法**：各后台任务分别做 SIGKILL/SIGTERM，状态可解释、无 sql: database is closed、无半成品。

### XL-036（P1，认证引导）：配置和账号 secret 同时失败时可无认证监听公网

- **位置**：`cmd/xlens/main.go:164-183,430-443,626-649`；`config/config.go:249-253`；`api/middleware.go:14-21`；`auth/mcp.go:22-31`。
- **描述/根因**：配置生成失败回退空 token，JWT secret 不可用又禁用账号系统，此时 REST/MCP 进入 permissive local admin；`--host 0.0.0.0` 可显式暴露。
- **复现/影响**：特定写入/权限故障组合下，服务不是 fail closed，而是将 REST/MCP 无认证开放给网络。
- **修复方向**：非 loopback 或无有效凭据且账号系统不可用时拒绝启动；宽松模式仅允许显式 insecure-local 并强制 loopback。
- **验证方法**：模拟配置与 secret 均不可用并设置公网 host，必须启动失败；显式本机开发模式才允许继续。

### XL-037（P2，SQLite 配置）：`database.path` 含 `?` 会静默关闭关键 PRAGMA

- **位置**：`storage/db.go:41-54`。
- **描述/根因**：路径包含 `?` 时 buildDSN 直接返回，完全不追加 WAL、busy_timeout、foreign_keys、synchronous。
- **复现/影响**：自定义带查询串的路径后，外键可能关闭，项目/扫描删除不再级联并产生孤儿，锁等待与 WAL 也失效。
- **修复方向**：区分普通文件路径与 DSN，始终正确合并 PRAGMA；连接后查询实际 PRAGMA 做启动自检。
- **验证方法**：普通路径和带查询串路径都断言 foreign_keys=1、journal_mode=WAL、busy_timeout 正确，删除无孤儿。

### XL-038（P2，日志可靠性）：轮转失败后持续向关闭文件写入并报告成功

- **位置**：`logging/logging.go:59-76,95-105`。
- **描述/根因**：rotate 先关文件，rename/open 失败不恢复句柄也不置 nil；Write 忽略后续写错误并返回 len(p),nil。
- **复现/影响**：权限、目录或磁盘异常导致 rename/open 失败后，文件日志持续丢失但调用方认为成功，故障与审计无法追查。
- **修复方向**：失败时恢复可写句柄或置 nil 重开，传播真实错误并向 stderr 告警，不能吞错。
- **验证方法**：注入 rename/open 失败，后续日志必须仍可写或返回明确错误，不得假成功。

### XL-039（P2，后台投递）：Schedule Fire 与通知游标均缺乏幂等/可靠投递

- **位置**：`service/orchestration/schedule.go:165-201`；`storage/schedule_repo.go:121-127`；`service/notify/notification.go:264-289,353-375`。
- **描述/根因**：Schedule 先 Create 再无条件 RecordRun，无 fire claim/CAS；通知即使渠道失败仍推进最大 seq，无重试状态。
- **复现/影响**：并发 Fire 可重复 run_count/改写 next_run；Webhook 临时故障通知永久丢失，崩溃又可能重复通知。
- **修复方向**：Schedule 使用 fire ID/版本 CAS 与 outbox；通知按事件+渠道维护 delivery、退避和死信。
- **验证方法**：并发 Fire 仅一次计数；500/超时/处理中重启可恢复且不重复，失败事件不提前推进。

### XL-040（P2，API 输入与分页）：部分列表可去掉 LIMIT，非法参数和约束错误语义不统一

- **位置**：`api/helpers.go:68-126`；`api/scans.go:39-48`；`service/scan/scan.go:775-784`；`storage/scan_repo.go:187-203`；`service/project` 与 `api/assets.go`。
- **描述/根因**：ScanService.List 未钳制 limit，repo 仅 Limit>0 才加 LIMIT，故 scans 的 0/负数可全量物化；非法时间/status 被当不过滤，项目重名等约束冲突可成为 500。
- **复现/影响**：大任务库下 viewer 可触发高内存响应；非法输入静默改变查询语义，客户端无法区分 4xx 与 5xx。
- **修复方向**：每个列表在 API/service/repo 分层执行硬上限，非法值 400/422；约束冲突映射 409，500 使用公共错误码并仅详细写日志。
- **验证方法**：0/负数/超大值、错误时间/status、重复项目分别验证响应条数、内存和状态码。

### XL-041（P2，配置生效）：多个公开配置未进入真实执行路径

- **位置**：`cmd/xlens/main.go:821-829,1040-1045`；`adapter/katana/adapter.go:51,155-162,187-193`；`service/platform/runtime_config.go:33-45`；`planner/stagePolicySnapshot`。
- **描述/根因**：Katana JSLuice/AutomaticFormFill/MaxPages/MaxResults/MaxBodyBytes 未完整传入，MaxResults 实际回落 200；capability timeout/max attempts 未完整接线；default_preset 从 normal 固定开始。
- **复现/影响**：YAML/env 显示已配置但引擎实际按其他值运行，爬取覆盖、重试和资源预算与运维预期不符。
- **修复方向**：建立 config→runtime→job→adapter 映射测试，逐项接线或明确标记废弃，删除误导性配置。
- **验证方法**：逐项覆盖 YAML 和环境变量，断言真实适配器收到并执行对应值。

### XL-042（P2，AI 持久化/恢复）：Run、Insight、Action 非原子且并发状态可覆盖

- **位置**：`ai/service.go:120-171`；`ai/js_api.go:203-254`；`ai/assist.go:157-207,435-453`；`storage/ai_action_repo.go:58-69`；`storage/ai_repo.go:57-62`。
- **描述/根因**：CreateInsight 后才 UpdateRun，失败会留下 running Run + 可见 Insight；启动只恢复 Action，其他 Run 永久 running；审批检查与更新无 CAS。
- **复现/影响**：最终更新失败或进程退出导致状态矛盾；并发 approve/reject/cancel 可重复模型调用并发生状态反转。
- **修复方向**：Run/Insight/Candidate 使用事务；按 Kind 恢复或标 interrupted；`UPDATE ... WHERE id=? AND status=?` 唯一消费者。
- **验证方法**：逐持久化点注入错误和进程重启；并发审批只有一个成功且状态不反转。

### XL-043（P2，Candidate 语义）：晋升证据不足、URL 未规范化，历史归属被覆盖

- **位置**：`storage/endpoint_repo.go:48-55`；`storage/endpoint_candidate_repo.go:47-57`；`ai/js_api.go:365-477`；`storage/ai_js_sink.go:49-59`。
- **描述/根因**：任何 scan 的同 method+URL 都可标记 promoted，不比较证据；URL 直接保留 raw；新 Run 覆盖 run_id/evidence_refs。非法 Method/confidence/参数位置还会 fail-open 为更强候选。
- **复现/影响**：不同证据同 URL 被误称“同证据复现”；URL 变体重复/不晋升；旧 Run 查询丢失历史， hallucination 可附任意合法 ref 成为 candidate。
- **修复方向**：统一 endpoint key，区分 independently_reproduced 与 same_evidence；Candidate 主实体与 Run observation 分离，非法枚举丢弃或 weak。
- **验证方法**：跨证据同 URL、默认端口/大小写/fragment/dot-segment、多 Run、非法枚举和空 origin 分别测试。正式 Endpoint 仍只能由 Merger 产生，此问题不是 AI 直接写事实。

### XL-044（P2，CLI/登录防护）：`xlens user` 公共参数无效，登录账户级限流字段错误

- **位置**：`cmd/xlens/main.go:122-126,271-280`；`api/ratelimit.go:50-69`；`api/auth.go:19-26`。
- **描述/根因**：user 子命令先以有限 FlagSet 解析，再二次 Parse 遇子命令停止，`--config/--data-dir` 不生效；限流只读 username/email，而真实字段是 userName。
- **复现/影响**：用户管理可能操作错误数据库；正常登录退化为 IP 限流，同账号跨 IP 无预期账户锁定，共享 IP 又可能误伤。
- **修复方向**：公共 flags 在第一次 Parse 前注册且只解析一次；限流支持 userName，使用账号+可信 IP 组合键并限制 map。
- **验证方法**：显式数据目录下 add/list/passwd 只写目标 DB；同账号跨 IP、同 IP 多账号和代理头场景计数正确。

### XL-045（P2，健康与停机）：健康检查不反映真实就绪，监听错误和停机清理不可靠

- **位置**：`cmd/xlens/main.go:674-678,727-746`；`logging/logging.go`。
- **描述/根因**：`/health` 固定 ok，不检查 DB/scheduler；Shutdown 错误忽略，worker 超时仍 stopped；ListenAndServe goroutine 直接 os.Exit(1)，defer 不执行。
- **复现/影响**：DB 失效仍被编排系统视为健康；端口占用绕过资源清理；worker 未退出却形成正常停机假象。
- **修复方向**：区分 liveness/readiness；监听错误走统一清理；Shutdown 返回明确失败并保留未决资源日志。
- **验证方法**：DB 断开、端口占用、worker 不退出分别测试状态码、清理和退出结果。

### XL-046（P2，第一方出站 SSRF）：通知测试与模板同步未复用统一 egress

- **位置**：`service/notify/notification.go:181-193`；`notify/notify.go:175-203`；`api/nuclei_sync.go:73-86,179-188`。
- **描述/根因**：通知 URL 只做必填校验，可 POST 到私网/metadata；模板源仅检查字面私网 IP，DNS 解析和重定向缺少逐跳校验。
- **复现/影响**：admin 配置私网通知形成盲 POST SSRF；模板域名解析到私网或公网 URL 重定向到私网形成盲 GET SSRF。
- **修复方向**：第一方出站统一安全 Transport，逐 IP/逐重定向校验；通知按业务限制协议和目的网段。
- **验证方法**：重定向链和受控 DNS 验证私网零请求，允许的通知目标正常。

### XL-047（P2，首注册）：并发首注册的第二名请求不会被拒绝，而会成为 viewer

- **位置**：`auth/service.go:59-99`；`storage/user_repo.go:30-53`。
- **描述/根因**：仓储事务保证只有一个 system_admin，但已有 admin 时继续创建 viewer，而 service 契约要求 registration closed。
- **复现/影响**：全新实例同时注册两个不同用户名，均创建成功，一个 admin 一个 viewer，产生非预期账号；无 system_admin 时即使已有 CLI viewer/admin，公开注册仍可授予 system_admin。
- **修复方向**：同一事务中已有 system_admin 就返回 ErrRegistrationClosed；首注册增加本机/一次性 setup token。
- **验证方法**：不同用户名并发注册仅一个账号成功；已有普通账号但无 system_admin 的引导路径必须明确授权。

### XL-048（P2，截图能力）：缺 Chromium 时自动截图全部失败但无有效告警

- **位置**：`adapter/httpx/adapter.go:169-176`；`service/scan/screenshot.go:185-232`；`cmd/xlens/main.go:482-490`。
- **描述/根因**：浏览器缺失虽有错误，但 CaptureScan 对每个资产直接忽略，全部失败仍返回 (0,nil)，上层不 Warn。
- **复现/影响**：干净机器无 Chrome 时，扫描看似正常完成但自动截图全部缺失，运维无法从能力状态或日志发现。
- **修复方向**：启动探测 Chrome 并暴露 capability；批量返回成功/失败计数和聚合错误，manual 操作显示明确原因。
- **验证方法**：无 Chrome 环境验证 capability、日志和前端提示；有 Chrome 时验证真实截图与清理。

### XL-049（P3，CSV 导出）：ICP 批量导出未中和公式单元格

- **位置**：`service/platform/icp.go:83-110`；`api/icp.go:143-178`。
- **描述/根因**：查询词和外部备案字段直接进入 CSV，只处理引号，没有处理 `= + - @` 与控制字符。
- **复现/影响**：以公式字符开头的输入或外部记录在 Excel 等软件中可能被求值，产生外链或数据泄漏，效果取决于表格软件。
- **修复方向**：所有文本单元格做公式前缀中和，覆盖控制字符和 BOM。
- **验证方法**：分别输入 `= + - @` 前缀字段，在目标表格软件确认按文本显示。

### XL-050（P3，前端链接）：漏洞参考链接未限制协议，危险 URL 需浏览器侧复核

- **位置**：`adapter/nuclei/adapter.go:312-334`；`components/custom/asset/asset-detail-drawer.vue:237-249`；`api/security.go:11-22`。
- **描述/根因**：模板 reference/template_url 直接进入 href，未限制 http/https。生产 CSP 不允许内联脚本，可能缓解 javascript:，开发环境需另验。
- **复现/影响**：恶意模板提供 javascript: 或危险协议并被点击时存在浏览器侧脚本候选；目前不能确认生产可利用 XSS。
- **修复方向**：仅允许 https/http，其他协议显示纯文本。
- **验证方法**：生产 CSP 与开发服务器分别点击危险链接，检查脚本执行和 localStorage；当前标为待动态验证。

### XL-051（P3，规则文件写入）：symlink 检查前先创建父目录

- **位置**：`service/rules/template.go:164-205`。
- **描述/根因**：prepareDestination 先 MkdirAll 再检查 symlink，受管根内已有指向外部的 symlink 时可先在外部创建目录。
- **复现/影响**：需要本地 symlink 前置条件，远程规则写入可在预期根目录之外新增目录；当前不能证明可写任意文件。
- **修复方向**：先逐级 Lstat 校验既有父目录，再安全创建，避免跟随根内 symlink并处理 rename 竞争。
- **验证方法**：根内 symlink 指向外部时，外部目录和文件均不得新增。

### XL-052（P3，状态可观测性）：target.state 不推进，完成事件使用旧进度且 hook 脱离生命周期

- **位置**：`storage/target_repo.go:153-161`；`scanner/planner/planner.go:160-165`；`scheduler/evaluate.go:242-276`；`cmd/xlens/main.go:612-617,736-746`。
- **描述/根因**：target 初始 pending 后生产链不更新；完成事件在最终 reportProgress 前使用旧 sc.Progress，completion hook 用 Background 且 shutdown 不等待。
- **复现/影响**：完成后 target 仍 pending，不能用于恢复；完成事件 findings/job 数可能过期，关机时 hook 与关库竞争或重复执行。
- **修复方向**：明确 target 状态语义或移除误导字段；先聚合再发事件；hook 持久化一次性执行并纳入 shutdown。
- **验证方法**：核对 terminal scan 的 target/progress/event 一致，hook 仅一次且关机无关闭后写入。

### XL-053（P3，AI 可观测性）：Chat total 不准确，工具轮次耗尽仍空答案 Completed

- **位置**：`service/ai_chat_exec.go:65-105`；`ai/chat.go:264-328`。
- **描述/根因**：search_assets 将默认最多 200 条的 len(items) 当 total；模型连续 6 次工具调用后未检查 final answer，仍 RunCompleted、answer 为空。
- **复现/影响**：资产超过 200 时模型误报总量；连续工具脚本使前端显示“没有返回内容”但状态成功。
- **修复方向**：调用 CountAssets 并返回 has_more；轮次耗尽设置 max_turns_exceeded/degraded 或强制总结。
- **验证方法**：构造 >200 资产和连续 6 次工具脚本，total 应真实，Run 不应普通 completed 空答案。

---

## 15. P0/P1/P2/P3 分类统计

| 等级 | 数量 | 编号 |
|---|---:|---|
| P0 | 3 | XL-001、XL-018、XL-019 |
| P1 | 23 | XL-002 至 XL-007、XL-020 至 XL-036 |
| P2 | 21 | XL-008 至 XL-016、XL-037 至 XL-048 |
| P3 | 6 | XL-017、XL-049 至 XL-053 |
| **合计** | **53** | — |

---

## 16. 当前项目风险

### 核心风险排序

1. **出网安全风险**：域名解析后的实际 IP 未校验，明确的私网/元数据禁止策略可绕过（XL-018）。
2. **状态与数据可信度风险**：扫描可错误完成，Lease 无 fencing 且重复执行可产生重复输出（XL-001、XL-019、XL-002、XL-020）。
3. **凭据与 AI 数据边界风险**：viewer 可读取多类认证材料；敏感证据外发、共享会话、模型 Key 跨 origin 外发（XL-031、XL-003、XL-004、XL-028）。
4. **AI 执行边界风险**：模型可通过 Chat 直接产生写操作，且可跨项目执行；间接提示词注入可转化为实际扫描和计划（XL-005、XL-027）。
5. **AI 产品闭环风险**：后端有模块不等于用户可用，控制台无法完成完整 AI 流程；缓存和预算也不可靠。
6. **扫描预算风险**：批次可绕过展开确认，未接线能力、Retry 配置和旧 DAG 漏消费会进一步放大资源消耗。
7. **运维恢复风险**：JWT 不撤销、多实例控制面、ICP/后台恢复、备份恢复和标准部署交付不足，无法承诺长期稳定运行。
8. **交付质量风险**：前端 Lint 门禁失败，浏览器级与真实模型/外部服务验证不足。

---

## 17. 修复优先级和建议

### 最应优先修复的 10 个问题

1. **XL-018**：在 resolver/Dial 层校验实际连接 IP，堵住私网与元数据访问绕过。
2. **XL-019**：为每次 Lease 引入 fencing token，旧 attempt 不得修改新 attempt。
3. **XL-001**：修复 `dead` 结算，先阻止错误完成和静默数据缺失。
4. **XL-002 + XL-020**：Lease 丢失立即取消旧执行，输出与完成建立幂等 ACK。
5. **XL-031**：viewer 不得读取项目、扫描、代理和通知认证材料。
6. **XL-028**：BaseURL 变化时禁止复用并外发已保存 API Key。
7. **XL-003 + XL-004**：Chat 按用户隔离，模型证据先脱敏。
8. **XL-027 + XL-005**：AI 工具强制项目隔离，所有写操作必须独立人工审批。
9. **XL-021 + XL-022**：调度串行/CAS，修复 Optional 提前完成和 SAN 后继截断。
10. **XL-007**：恢复批次逐目标展开确认，不能默认 Confirm=true。

### 推荐实施顺序

- **第一阶段（出网与调度阻断）**：XL-018、XL-019、XL-001、XL-002、XL-020、XL-021，并增加真实 DNS/Lease/崩溃/重试集成测试。
- **第二阶段（凭据与 AI 数据安全）**：XL-031、XL-028、XL-003、XL-004、XL-027、XL-005、XL-030、XL-032。
- **第三阶段（扫描与 AI 闭环）**：XL-006、XL-007、XL-008、XL-009、XL-010、XL-022 至 XL-026、XL-029、XL-042、XL-043。
- **第四阶段（交付与运维）**：XL-011 至 XL-017、XL-033 至 XL-053，补浏览器 E2E、备份恢复、单实例和干净环境部署验证。

每阶段都应先补回归测试再改实现，尤其不能用“正常测试仍通过”替代故障语义验证。

---

## 18. 最终可用性结论

### 对十个交付问题的明确回答

1. **XLens 目前能否直接投入实际使用？**  
   不建议直接投入。正常功能实现广泛，但 P0 出网与调度错误和多项 P1 安全/闭环问题尚未解决。

2. **能否完成一次完整的扫描任务？**  
   代码具备完整正常路径，用户也说明已验证；但异常恢复路径可能错误完成，因此不能对所有运行情况保证“完整”。

3. **扫描结果是否能够完整、正确地进入数据库？**  
   正常路径有明确 Reduce/Merger/Repository 和测试；但 dead 误完成、Lease 竞争及输出重复使完整性无法保证。

4. **前端是否能够完整管理项目、任务和资产？**  
   普通项目、任务和资产主流程基本接通；批次确认、跨页查询/导出和角色体验存在缺陷，AI 管理不完整。

5. **前后端是否真正打通？**  
   常规业务已打通；AI Run、Assist、Candidate 没有打通。

6. **AI 分析功能是否真正形成闭环？**  
   没有。后端部分闭环存在，但前端缺入口，并存在证据脱敏、共享历史、审批和取消问题。

7. **任务调度是否能够应对异常和重启？**  
   不能可靠应对。两个隔离复现已证明 dead 误成功和 Lease 丢失不取消旧执行。

8. **是否存在数据丢失、重复或错误关联风险？**  
   存在。包括 dead 导致输出缺失、旧新 Worker 重复写、截图孤儿文件和共享 AI 数据残留。

9. **是否存在影响实际使用的安全问题？**  
   存在。重点是 DNS 解析后出网绕过、viewer 凭据暴露、AI 证据外发、共享 Chat、跨项目/未审批写工具、模型 SSRF 和当前敏感文件权限。

10. **目前最应该优先修复的 10 个问题是什么？**  
    依次为 XL-018、XL-019、XL-001、XL-002+XL-020、XL-031、XL-028、XL-003+XL-004、XL-027+XL-005、XL-021+XL-022、XL-007。

### 分级使用判断

| 使用标准 | 判断 | 依据 |
|---|---|---|
| 可以用于内部测试 | **可以，但应隔离数据和目标** | 主功能实现丰富，适合继续修复验证；不得使用真实 secret 或未经批准的扫描目标 |
| 可以用于受控的小规模实际使用 | **当前不建议** | P0 可造成出网越界和错误完成，P1 涉及数据泄漏和预算绕过，需先修复阻断项 |
| 可以用于长期稳定运行 | **不可以** | 故障恢复、输出幂等、备份恢复和运维验证不足 |
| 可以用于生产环境 | **不可以** | 存在 P0 和多项 P1，尚未满足数据完整性及安全底线 |

# 最终结论：**C. 暂不建议投入使用**

结论依据不是“功能未开发”，而是核心功能已有大量真实实现和测试，但当前存在三个 P0：已动态复现的 `dead` 调度状态错误、静态确认的 DNS 解析后出网绕过，以及 Lease 缺少 fencing。另有 viewer 凭据暴露、AI 项目/密钥边界、敏感证据外发、未审批写工具、批次预算绕过和 AI 前端未闭环等 P1 问题。

应先完成全部 P0/P1 及对应回归测试，再重新评估是否可调整为 **B（基本可用，但需要修复部分问题）**。在完成模型数据边界、故障注入、备份恢复和干净环境部署验证之前，不应评为 A，也不应承诺长期稳定或生产可用。
