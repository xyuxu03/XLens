# XLens AI 模块接入方案（Eino ADK）

- 日期：2026-11-10
- 状态：M0/M1/M2 已交付，M3 Assist 有界补测闭环已实现；下一步 M4 API Recon
- 范围：仅 AI 模块及必要接入点
- 技术决策：在 XLens 内嵌 Eino ADK，保持 Go 单二进制；不引入 Norma、独立 Harness 服务或 ARTEX 应用层代码

## 1. 目标

在传统扫描器保证覆盖率的基础上，为 XLens 增加三类 AI 能力：

1. **Service Insight**：理解未知或冲突的 HTTP/TCP/TLS/Web 证据，补充服务、框架、用途和优先级判断。
2. **API Recon Understanding**：理解 JS、前端路由、请求封装、权限逻辑和运行时流量，产生端点/参数候选及后续采集建议。
3. **Bounded Recon Planner**：发现覆盖缺口，生成受约束的补测 Action，经审批后复用现有扫描服务执行并回收结果。

最终形成：

```text
传统扫描产生事实
→ AI 按需读取证据并推理
→ AIInsight 保存有证据引用的判断
→ ReconAction 经受控流程执行补测
→ 扫描器验证候选并写回真实资产
```

AI 是可选增强。模型不可用、超时、超预算或返回非法结果，不得影响基础扫描任务。

## 2. 已确定的设计决策

### 2.1 Harness

- 使用 **Eino ADK**，作为 Go 库内嵌 XLens。
- 不使用 Norma，不开发双 Harness 适配。
- 不独立部署 Agent/Harness 服务。
- 锁定 Eino 与 eino-ext 的明确版本，禁止跟随 main 自动升级。
- Eino 特有类型限制在适配层，AI 领域模型和 XLens 扫描器不直接依赖其内部类型。

### 2.2 Agent 使用方式

- 简单分类、单簇服务识别、格式化：直接使用 ChatModel，不进入 Agent Loop。
- 多步证据调查、API Recon、补测规划：使用 ChatModelAgent。
- 不使用多 Agent、DeepAgents、Supervisor、Planner + N Workers 或 Subagent。
- 多目标并行由 Go 程序负责，不为每个目标创建一个 LLM Agent。

### 2.3 证据

- 按用户决定，**不做脱敏**。完整证据允许发送给用户配置的模型端点。
- 截断、预览、分片和摘要只用于 Token/上下文治理，不用于隐去内容。
- 原始证据完整保留；模型通过 EvidenceRef 和分片接口按需读取。
- 不输出 API Key 等 XLens 自身配置秘密；这与目标证据不脱敏是两回事。

### 2.4 事实与执行

- AI 不直接写“已验证资产”，只写 AIInsight 和候选建议。
- `confidence` 与 `verification` 分离，模型自报高置信度不等于已验证。
- AI 不使用通用 Bash、Write/Edit、任意 HTTP、任意代码执行或模型生成 Nuclei 模板直接运行。
- 所有主动补测统一生成 ReconAction，由 Go 校验后调用现有扫描服务。
- `/mcp/core` 保持六工具不变；内部 AI 直接调用 Go Service，不通过 HTTP 自调 MCP。

### 2.5 ARTEX 的使用边界

- ARTEX 仅作为 Planner/Worker 分工、证据写回、长会话和 API Recon 方法参照。
- 不复制 ARTEX 的 AGPL 应用代码、双图、数据库、提示词全文或 Skill 代码。
- 不照搬其高频 Planner 唤醒和多 Worker Token 消耗模式。

## 3. 非目标

本方案不负责：

- 修改扫描 Recipe、Worker、Reducer、Task/Batch 内部实现；
- 实现子域名、DNS、端口、HTTP、TLS、爬虫、浏览器或 Nuclei 采集器；
- 建设项目资产拓扑和基础资产页面；
- 引入第二套任务引擎、资产图或数据库；
- 实现完整自主渗透、漏洞利用和通用 Shell Agent；
- 首版实现多 Agent、自动指纹规则发布或自动漏洞检测。

动态 API Recon 所需的浏览器 Hook、SPA 点击和流量录制由扫描器模块提供；AI 模块消费其证据并提出采集建议。

## 4. 总体架构

```text
┌────────────────────────── XLens ──────────────────────────┐
│ AI Application                                            │
│  ├─ AIService / AIRun 生命周期                            │
│  ├─ Service Insight                                       │
│  ├─ API Recon Understanding                               │
│  ├─ Bounded Recon Planner                                 │
│  └─ Budget / Cache / Audit                                │
│                                                           │
│ XLens Domain Ports                                        │
│  ├─ EvidenceReader / EvidenceBackend                      │
│  ├─ AssetReader / CoverageReader                          │
│  ├─ ReconRunner / ActionValidator                         │
│  └─ AIStore                                               │
│                                                           │
│ Eino ADK Adapter                                          │
│  ├─ ChatModel（一次性分析）                                │
│  ├─ ChatModelAgent（多步调查）                             │
│  ├─ Reduction（大工具输出转存与引用）                       │
│  ├─ Summarization（必要时历史摘要）                         │
│  ├─ Runner / Callback（执行、事件和指标）                   │
│  └─ Checkpoint / Interrupt / Resume（审批恢复）             │
│                                                           │
│ XLens AI Tools                                            │
│  ├─ search_assets                                         │
│  ├─ get_asset_neighborhood                                │
│  ├─ get_coverage_gaps（接口就绪后启用）                     │
│  ├─ get_evidence / get_evidence_slice                     │
│  ├─ record_insight                                        │
│  ├─ propose_capability                                    │
│  └─ get_action_result                                     │
│                                                           │
│ SQLite + JSONL Transcript + Content-addressed Blob Store   │
└───────────────────────────────────────────────────────────┘
```

## 5. 与其他模块的协作契约

AI 包定义小接口，由现有服务适配，不让扫描器依赖 AI 包。

```go
type EvidenceReader interface {
    Get(ctx context.Context, projectID, evidenceID string) (Evidence, error)
    Slice(ctx context.Context, projectID, evidenceID string, offset, limit int) (EvidenceSlice, error)
}

type AssetReader interface {
    Search(ctx context.Context, projectID string, q AssetQuery) (AssetPage, error)
    Neighborhood(ctx context.Context, projectID, assetID string) (AssetNeighborhood, error)
}

type CoverageReader interface { // 首版可选；未实现时返回 ErrUnsupported
    Gaps(ctx context.Context, projectID, scanID string) ([]CoverageGap, error)
}

type ReconRunner interface {
    Start(ctx context.Context, action ReconAction) (string, error) // 返回现有 scan/task ID
    Wait(ctx context.Context, runID string) (ActionResult, error)  // 在 Agent 外调用
    Cancel(ctx context.Context, runID string) error
}

type ActionValidator interface {
    Validate(ctx context.Context, action ReconAction) error
}
```

约束：

- `projectID` 来自服务端 AIRun 上下文，不能由模型改写。
- 所有证据读取、资产读取和 Action 都重新检查项目归属。
- Action 在执行前由 XLens 再校验 Scope；不能因为模型给出目标就信任。
- ActionExecutor 在 Agent 外等待扫描，避免一个工具调用长期阻塞模型会话。
- 扫描器/拓扑模块可读取 AIInsight 作为覆盖层，但 AIInsight 不进入扫描器事实归并主链。

## 6. Eino ADK 的具体使用范围

### 6.1 ChatModel

用于：

- 服务与框架识别；
- 相似响应簇的用途分类；
- 简单摘要与结构化输出；
- 端点参数归并。

要求：

- 严格 JSON Schema；
- 限制输出大小；
- 非法 JSON 最多一次纠错重试；
- 缓存键包含模型、Prompt 版本、证据哈希和输出 Schema 版本。

### 6.2 ChatModelAgent

用于：

- 多证据 API Recon；
- 跨资产局部调查；
- 覆盖缺口分析与补测建议。

要求：

- 首版 `MaxIteration` 默认 16；
- 仅注册 XLens 白名单工具；
- 禁用通用 Shell、文件修改和默认 Subagent；
- 所有中间结论立即 `record_insight`，不能只留在最终自然语言总结中。

### 6.3 Reduction

实现 Eino Reduction Backend：

- 大工具结果原文写入内容寻址 Blob Store；
- 返回 EvidenceRef、内容哈希、大小和预览；
- 旧工具结果清理后仍可通过 `get_evidence_slice` 回读；
- 按工具配置预览和清理策略；
- Blob 路径不能由模型指定，避免任意文件读写。

### 6.4 Summarization

- 先通过 Reduction、去重和结构化 AIRun 状态减少上下文。
- 达到阈值后才启用 Summarization。
- 可配置独立摘要模型；未配置时复用主模型。
- 原始目标、当前 Todo、未验证 Insight 和待执行 Action 必须结构化保留，不能只存在摘要文本中。
- Transcript 路径仅供系统回查，不开放任意文件读取工具。

### 6.5 Checkpoint / Interrupt / Resume

- 人工审批使用 Eino Checkpoint + Interrupt/Resume。
- 实现 SQLite CheckPointStore，内存测试 Store 同步实现。
- 区分两种恢复：
  - **审批恢复**：从 Eino Checkpoint 精确恢复；
  - **进程重启**：从 JSONL Transcript 的最后一个完整轮次恢复；未完成的流式模型轮次丢弃，正在执行的扫描通过已有 run ID 接续，不重复创建。
- 首版不承诺任意工具执行中途的精确回放。

### 6.6 暂不使用的功能

- DeepAgents；
- Supervisor / Coordinator；
- 默认 Subagent；
- Shell 和文件编辑工具；
- 与当前需求无关的 Compose 复杂图编排。

## 7. 数据与持久化设计

迁移编号在实现时与其他 AI 工作协调，不在方案中固定。

### 7.1 `ai_run`

主要字段：

- `id`, `project_id`, `scan_id`, `subject_asset_id`；
- `kind`: `service_insight | api_recon | recon_planner`；
- `mode`: `analyze | assist | auto_recon`；
- `status`: `pending | running | waiting_approval | waiting_action | completed | failed | cancelled | interrupted`；
- `provider`, `model`, `prompt_version`；
- `iteration`, `action_round`；
- `input_tokens`, `output_tokens`, `cached_tokens`, `model_calls`；
- `budget_snapshot`, `error`, `created_at`, `started_at`, `finished_at`。

### 7.2 `ai_insight`

- `id`, `run_id`, `project_id`, `asset_id`；
- `kind`, `summary`, `labels`, `payload`；
- `confidence`: `low | medium | high`；
- `verification`: `inferred | verified | rejected`；
- `evidence_refs`；
- `provider`, `model`, `schema_version`, `evidence_hash`；
- `created_at`。

AIInsight 不直接覆盖传统指纹。拓扑与资产页面可叠加显示。

### 7.3 `ai_action`

- `id`, `run_id`, `project_id`；
- `capability`, `targets`, `rate`, `reason`, `evidence_refs`；
- `status`: `proposed | approved | running | done | failed | rejected | cancelled`；
- `recon_run_id`, `result_summary`, `error`；
- `dedupe_key`, `created_at`, `decided_at`, `finished_at`。

`dedupe_key` 由项目、能力、规范化目标和有效策略生成，防止模型重复补测。

### 7.4 `ai_event` 与 `ai_checkpoint`

- `ai_event` 保存 UI/审计所需的轻量事件，不重复存大证据。
- `ai_checkpoint` 保存 Eino Checkpoint ID、AIRun、序列化状态和更新时间。
- 完整会话消息使用 `<data>/ai/transcripts/<run-id>.jsonl` 追加保存。
- 大原文使用 `<data>/ai/blobs/<sha256>` 内容寻址保存，数据库只保留引用。

### 7.5 配置

首版复用 SettingsStore：

- 主模型：provider、base_url、model、api_key、context_window、max_output、reasoning 参数；
- 可选摘要模型；
- 并发、超时、默认预算；
- 最近测试状态。

API Key 只写不读，配置查询返回掩码；不使用目标证据脱敏逻辑。

## 8. XLens AI 工具规约

### 8.1 `search_assets`

- 项目由 AIRun 绑定；
- 支持类型、文本、来源和少量标签过滤；
- 默认 20、最大 50；
- 返回紧凑资产与分页信息，不返回整个项目。

### 8.2 `get_asset_neighborhood`

- 首版只取直接邻居；
- 返回节点、关系、来源和必要属性；
- 限制节点数，复杂图遍历由后续拓扑接口提供。

### 8.3 `get_evidence` / `get_evidence_slice`

- 先返回元数据、类型、大小、哈希和预览；
- 模型按需读取指定区间；
- 不接收文件路径，只接受 Evidence ID；
- 不因为“不脱敏”就把所有大证据一次性塞入 Prompt。

### 8.4 `record_insight`

- 严格验证 Schema、项目、资产和 EvidenceRef；
- 无有效证据引用的结论拒绝入库；
- 只记录 AI 推断，不直接改变资产验证状态；
- 按证据哈希和内容去重。

### 8.5 `propose_capability`

- 首版能力：`subdomain | resolve | port | web | tls | crawl`；
- `api_recon` 在扫描器能力接口就绪后启用；
- `nuclei` 不进入自动白名单；
- 仅创建 Action，不在工具内直接启动扫描；
- 返回 action ID 和校验结果。

### 8.6 `get_action_result`

- 只读取当前 AIRun 已关联 Action；
- 返回状态、增量资产摘要和新 EvidenceRef；
- 不返回完整扫描结果集。

## 9. AI 工作流程

### 9.1 Service Insight

```text
用户/系统选择项目、扫描或资产
→ 筛选传统指纹未知/冲突的样本
→ 按响应与证据特征聚类
→ 每簇选择代表证据
→ ChatModel 一次或少数几次调用
→ 校验输出与证据引用
→ 保存 AIInsight
→ 完成，不产生网络补测
```

首条生产垂直闭环只做只读分析。

### 9.2 Assist 补测

```text
基础扫描完成或用户手动启动
→ Agent 查询少量资产/证据
→ record_insight 增量写回
→ propose_capability
→ AIRun waiting_approval
→ 用户批准/拒绝/修改
→ ActionExecutor 调现有 ReconRunner
→ Agent 外等待结果
→ 结果摘要与新证据进入下一轮
→ 达到预算或没有新方向后完成
```

### 9.3 Auto Recon（后续默认关闭）

仅在 assist 流程稳定后启用：

- 仅白名单低危能力；
- 最多 2 个 Action Round；
- 自动审批仍执行相同 Scope、去重和硬预算；
- 任何异常都退回 waiting_approval 或 completed，不无限重试。

## 10. Token 与预算治理

初始默认值仅作为首版护栏，后续根据评测调整：

| 项目 | 默认值 |
|---|---:|
| Agent MaxIteration | 16 |
| 单 AIRun 模型调用上限 | 20 |
| 单 AIRun 总 Token 上限 | 100,000 |
| Action Round | 2 |
| 单 AIRun Action 数 | 3 |
| 墙钟时间 | 15 分钟 |
| 资产查询默认/最大 | 20 / 50 |
| 单证据默认预览 | 12 KiB |
| 单次证据分片上限 | 32 KiB |

必须实现：

- 简单任务不进入 Agent；
- 默认单 Agent；
- 无心跳模型调用；
- 静态 System Prompt，动态项目态势放 User/Tool；
- 资产、证据、Action 和负结果去重；
- 同一证据哈希 + Prompt + 模型缓存；
- 扫描等待期间不调用模型；
- 预算耗尽进入明确终态，并保留已写回 Insight；
- 统计“每个新增验证资产的 Token”，而不只统计总 Token。

## 11. REST 与前端边界

### 11.1 REST（首版）

```text
GET  /api/v1/ai/config
PUT  /api/v1/ai/config
POST /api/v1/ai/config/test

POST /api/v1/ai/runs
GET  /api/v1/ai/runs
GET  /api/v1/ai/runs/:id
POST /api/v1/ai/runs/:id/cancel
GET  /api/v1/ai/runs/:id/events

POST /api/v1/ai/actions/:id/approve
POST /api/v1/ai/actions/:id/reject

GET  /api/v1/ai/insights
```

写操作沿用现有管理员/操作员权限，Viewer 只读。AI capabilities 加入现有能力状态，未配置模型时前端给出明确提示。

### 11.2 前端

AI 模块负责：

- AI 设置页；
- AI Run 列表与详情；
- 模型调用、Token、工具事件和错误展示；
- Insight 列表与证据引用；
- Action 批准/拒绝与结果状态。

提供可嵌入的 AIInsight 面板，扫描详情、资产详情和拓扑页由其他 AI 集成。沿用 SoybeanAdmin/Vue/NaiveUI 和默认浅色主题。

## 12. 建议代码边界

```text
internal/ai/
  types.go           AIRun/Insight/Action/Evidence 等领域类型
  ports.go           Evidence/Asset/Coverage/ReconRunner 接口
  service.go         AI 应用服务与生命周期
  budget.go          硬预算与 Usage
  config.go          模型配置
  evidence.go        EvidenceRef、Blob、分片与缓存键
  insight.go         Service Insight
  planner.go         有界补测流程
  tools.go           XLens 工具及校验
  prompts/           版本化 Prompt 与 JSON Schema
  einoadk/           唯一 Eino 适配层：Model/Agent/Reduction/Resume

internal/service/ai_adapters.go  现有 XLens Service → AI Port
internal/storage/ai_repo.go      SQLite AI Store
internal/storage/mem/ai.go       mem AI Store
internal/api/ai.go               薄 REST Transport
web/src/views/ai/                AI 设置与 Run 页面
```

具体文件名可随实现微调，但必须保持：

- Eino 类型不进入扫描器；
- AI 业务不依赖 Gin/Vue；
- Store 同时支持 SQLite 和 mem；
- 迁移与其他 AI 工作协调，避免编号冲突。

## 13. 分阶段实施与验收

### M0：Eino 技术验证（先做，不扩展产品功能）

验证：

1. 选定稳定版本并能与 XLens 共同构建；
2. OpenAI 兼容端点的普通调用与工具调用；
3. 三个 XLens 自定义工具；
4. Reduction 原文转存和分片回读；
5. Summarization 触发后目标与证据引用仍可恢复；
6. SQLite Checkpoint 跨 Runner 恢复；
7. 取消、超时、非法 JSON 和模型错误进入终态。

通过后才进入主模块。若模型端点工具调用不兼容，先解决 Provider，不在业务层堆补丁。

### M1：AI 基础设施

交付：

- 配置、主模型与可选摘要模型；
- AIRun/Insight/Action/Event Store；
- Evidence Blob/Transcript；
- 预算、审计、取消和基础 REST；
- Fake ChatModel 与 mem Store 测试。

验收：未启用 AI 时 XLens 行为完全不变；AI 配置错误不影响扫描。

### M2：Service Insight 垂直闭环（首个生产版本）

交付：

- 证据选择与聚类；
- ChatModel 结构化分析；
- AIInsight 持久化、查询和前端展示；
- 缓存与 Token 统计；
- 本地样本评测集。

验收：

- 无证据引用不能入库；
- 相同证据不重复调用；
- 模型故障不影响扫描；
- 输出可追溯到原始证据；
- 评测统计准确率、误报率和单样本 Token。

### M3：单 Agent + Assist 补测闭环（已实现）

当前生产实现包括两个白名单工具、逐 Action 人工审批、SQLite Checkpoint 跨实例恢复、现有 ScanService 单能力适配、Action 去重、最多两轮及扫描结果摘要。每轮仅允许一个 Action，目标禁止 CIDR/range/ASN，速率仅 slow/normal，未开放 Override 或 Nuclei。已验证审批前不创建扫描、重复审批不重复执行、扫描等待无模型调用、取消 AIRun 不隐式停止独立扫描。

交付：

- ChatModelAgent 与白名单工具；
- ReconAction 审批；
- ReconRunner 适配；
- Checkpoint/Resume；
- Action 结果摘要与最多两轮补测。

验收：

- 越界目标在工具层和执行层均被拒绝；
- 重复 Action 不重复执行；
- 审批可跨进程恢复；
- 扫描等待不消耗模型 Token；
- 模型取消不取消已独立运行的扫描，除非用户显式停止 Action。

### M4：API Recon Understanding

交付：

- JS/chunk/运行时流量证据契约；
- API Recon Prompt 与输出 Schema；
- 端点、路由、参数候选和 EvidenceRef；
- 与扫描器验证状态对接；
- 静态与运行时覆盖率对照评测。

验收以“新增且验证通过的端点/参数”为准，不以模型输出数量为准。

### M5：有限自动化

- 默认关闭 `auto_recon`；
- 扫描完成后可选触发 AI；
- 仅自动批准白名单低危能力；
- 完成准确性、安全性、成本和终态评测后才开放。

### 多 Agent 决策

明确不做多 Agent。XLens 是纯信息收集与公网暴露面梳理工具，不建设自主渗透 Agent 体系；复杂并行由 Go 程序和现有扫描任务承担。

## 14. 测试计划

### 单元测试

- 输出 Schema 与非法 JSON；
- EvidenceRef 越权、越界和分片边界；
- Scope 与 Action 白名单；
- 去重键和缓存键；
- 预算与取消；
- 模型超时、429、5xx 和空响应；
- Prompt 注入文本不能绕过工具约束。

### 集成测试

- Fake ChatModel 驱动工具循环；
- SQLite 与 mem 行为一致；
- Reduction 大结果转存和回读；
- Summarization 后目标/Insight/Action 不丢失；
- Checkpoint 跨实例恢复；
- 进程重启不重复创建扫描；
- 相关竞态测试。

### 端到端测试

使用本地可控 HTTP/JS/TLS 样本，不对公开目标做测试：

1. 服务识别：证据 → Insight → REST/UI；
2. Assist：Agent → Action → 批准 → Fake ReconRunner → 结果；
3. 模型关闭/崩溃时基础扫描照常完成；
4. AI 失败后所有 AIRun 均能进入终态。

### 效果评测

对比 AI 关闭与开启：

- 服务识别准确率、未知率、误报率；
- 新增且验证通过的端点和参数；
- 单目标/单新增验证资产 Token；
- 总耗时、模型调用数、缓存命中；
- 重复工具调用率；
- 恢复成功率与终态率。

## 15. 主要风险与控制

| 风险 | 控制 |
|---|---|
| Eino ADK 版本迭代带来兼容变化 | 锁版本、适配层、合约测试，升级独立进行 |
| 大证据导致 Token 失控 | Reduction、分片、聚类、缓存、硬预算 |
| 模型看似聪明但重复调查 | Action 去重、负结果记录、有限轮次 |
| 摘要丢失关键资产和证据 | 结构化 AIRun/Insight/Action，EvidenceRef 回查 |
| 网页提示注入驱动错误操作 | 工具白名单、服务端项目绑定、Scope 再校验、无 Bash |
| AI 结论污染资产真值 | AIInsight 独立、verification 分离、扫描器验证 |
| 审批或重启重复执行扫描 | Action dedupe_key + recon_run_id 接续 |
| 远程模型完整证据成本或合规问题 | 用户显式配置模型和启动 AI；保留完整审计，不做隐式后台上传 |
| ARTEX 许可证污染 | 只借鉴方法，独立实现，不复制其应用代码 |

## 16. 当前实际开发范围

已交付 **M0 + M1 + M2 + M3**：

1. Eino 技术验证；
2. AI 配置、Store、Evidence、AIRun、预算和 REST 基础；
3. Service Insight 只读闭环与最小前端；
4. 单 ChatModelAgent、白名单工具、ReconAction 审批、SQLite Checkpoint 和现有 ScanService 补测闭环；
5. Fake Provider、SQLite/mem、跨实例恢复、两轮/去重/取消及前端合约测试。

仍不包含：

- 默认自动审批或自主无限补测；
- 多 Agent；
- 完整 API Recon；
- Shell/代码执行；
- 扫描器和 Task/Batch 内部逻辑改动；
- 资产拓扑实现。

下一阶段为 M4：先由扫描器提供 JS/chunk/运行时流量证据契约，再实现 API Recon Understanding；不为 AI 开放通用 HTTP 或 Bash。
