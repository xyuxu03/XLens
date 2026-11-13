# XLens AI-Native Asset Intelligence 架构与实施规划方案书

> 版本：v1.0  
> 目标：在现有 XLens 基础上，建设统一的资产情报数据底座，让 XLens 内置 AI 与外部 AI Agent 通过同一套接口消费资产数据。  
> 核心原则：**规则采集与解析为主，AI 按需增强；资产事实为中心，AI 结论为补充；不把攻击、漏洞验证或主动接口探测纳入本项目范围。**

---

## 0. 给实施 Agent 的执行说明

本方案是增量架构规划，不是要求推倒重做 XLens。

开始编码前，必须先阅读现有代码和项目文档，尤其检查以下现有能力是否已经实现：

- Go + SQLite + 单二进制运行架构。
- 现有扫描任务、能力注册、pipeline、recipe、policy 和 adapter 体系。
- katana 爬虫及 JS 采集配置。
- `api_extract` / JS 提取能力，以及 endpoint、param 等结果模型。
- Asset、Evidence、资产关联和历史变化相关数据结构。
- Batch、Scan、Schedule、Diff 和通知机制。
- 现有 REST API、MCP Server、MCP Token 权限和审计机制。
- 内置 AI 对话、模型提供商配置、工具调用和社交软件远程控制能力。

**重要：随附的《XLens 公网暴露面扫描器 — 开发路线图》描述了 Go + SQLite + 单二进制架构，以及 S0–S8 的计划内容；该文件中的任务复选框没有勾选，不能据此判断这些功能已经完成。Agent 必须以实际代码、测试和运行结果判断现状。**

### Agent 必须遵守的实施方式

1. 先完成仓库审计，产出“现状—目标—差距”表，再开始修改代码。
2. 已经存在且满足要求的功能直接复用，不得另建平行实现。
3. 优先扩展现有 Service、Storage、Pipeline、MCP 和 API，不随意新建一套架构。
4. 不进行大规模重构，不改变现有任务执行语义，不破坏既有 API/MCP 兼容性。
5. 按本方案的 PR 顺序分阶段提交；每个 PR 都必须有测试、迁移说明和验收结果。
6. 未确认现有数据库结构前，不得直接创建重复表或重复字段。
7. 不允许为了“AI 化”而把确定性逻辑改成 LLM 调用。
8. 如果现有实现与本方案存在差异，先说明差异及最小兼容方案，不得擅自推翻现有设计。

---

# 1. 产品定位与边界

## 1.1 产品定位

XLens 是一个持续运行的资产情报生产平台（Asset Intelligence Platform）。

它负责：

- 发现和采集授权范围内的域名、IP、端口、网站、页面、技术指纹等资产信息。
- 对网站公开可获取的静态资源进行采集和解析，包括 HTML、JavaScript、公开 Source Map 等。
- 从静态内容中提取 API 路径、HTTP 方法、参数线索、路由和第三方服务引用等情报。
- 对数据进行标准化、去重、归并、关联和历史变更追踪。
- 保存事实数据及其原始来源证据。
- 通过 REST API、MCP 和导出能力向内部 AI、外部 AI Agent 及其他系统提供统一的数据服务。
- 通过可选 AI 能力补充资产语义、项目摘要、变化摘要和自然语言查询。

## 1.2 明确不做

XLens 在本规划中是信息资产收集与情报服务平台，不是攻击执行平台。

不得新增以下能力：

- 漏洞利用、Exploit、PoC 执行或攻击链执行。
- 对提取出的 API 自动发起请求、探测、参数测试、模糊测试或可达性验证。
- 登录尝试、口令猜测、认证绕过、权限提升或会话劫持。
- 自动提交表单或执行目标网站 JS 来触发业务请求。
- 对目标网站进行主动漏洞验证。
- 将静态提取到的接口标记为“可访问”“存在漏洞”或“已验证”，除非未来有明确独立、授权且经过评审的功能定义；本方案不实现此类验证。

特别说明：从 JS 中发现 `/api/user/profile`，仅代表静态代码中出现了该路径线索，不代表服务器存在该接口，更不代表接口可访问。

## 1.3 核心设计原则

| 原则 | 要求 |
|---|---|
| 资产事实优先 | 资产、API、参数和来源等事实由采集器和规则解析器产生，AI 不得改写事实 |
| AI 可关闭 | 未配置 AI 或 AI 服务不可用时，核心采集、解析、查询和导出仍完整可用 |
| 同一数据底座 | 内置 AI 和外部 Agent 查询同一套数据库和查询服务 |
| 规则为主 | 下载、解析、去重、统计、关联、Diff 均使用确定性代码 |
| AI 按需 | 仅在首次摘要、重要变化或用户明确提问等场景调用 AI |
| 证据可追溯 | 每条重要发现可追溯到 URL、文件哈希、页面、代码位置和采集时间 |
| 增量处理 | 文件内容未变化时不重复解析；解析结果未变化时不重复 AI 增强 |
| 有界运行 | 请求数量、文件大小、并发、超时、结果量和 Token 都有硬限制 |
| 向后兼容 | 尽量扩展现有模型和接口，不破坏既有任务、查询和 MCP 工具 |
| 最小基础设施 | 保持现有 Go + SQLite + 单二进制方向，不引入 Celery、RabbitMQ、MongoDB 或微服务 |

---

# 2. 目标架构

## 2.1 逻辑架构

```mermaid
flowchart TB
    subgraph COLLECT[数据采集层]
      A1[域名 / DNS / IP / 端口]
      A2[HTTP / 网站 / 指纹]
      A3[HTML / 页面 / JS 文件]
      A4[证书 / 其他公开资产信息]
    end

    subgraph PROCESS[确定性处理层]
      B1[标准化与去重]
      B2[JS 静态解析 / AST]
      B3[API / 参数 / 路由提取]
      B4[资产关系归并]
      B5[哈希与增量 Diff]
    end

    subgraph STORE[统一资产情报底座]
      C1[(SQLite 结构化数据)]
      C2[(原始证据 / 文件存储)]
      C3[资产关系与历史变化]
    end

    subgraph AI[可选 AI 增强层]
      D1[AI 增强调度器]
      D2[语义分类与摘要]
      D3[缓存 / Token 预算 / 模型路由]
      D4[自然语言查询编排]
    end

    subgraph GATEWAY[统一数据服务层]
      E1[共享 Query Service]
      E2[REST API]
      E3[MCP Server]
      E4[JSON / CSV 导出]
      E5[资产变化查询]
    end

    F1[XLens 内置 AI]
    F2[外部 AI Agent]
    F3[第三方系统]

    COLLECT --> PROCESS --> STORE
    STORE --> AI
    STORE --> GATEWAY
    AI --> STORE
    GATEWAY --> F1
    GATEWAY --> F2
    GATEWAY --> F3
```

## 2.2 关键架构决策

### 决策 A：一个资产事实底座，两个 AI 消费入口

- XLens 内置 AI 通过内部 Service / Tool Adapter 调用统一 Query Service。
- 外部 AI 通过 MCP 或 REST 调用同一个 Query Service。
- 两类调用使用同一套过滤、权限、分页、项目隔离和数据序列化逻辑。
- 不允许内置 AI 和 MCP 各自实现一套 SQL 查询或资产聚合逻辑。

### 决策 B：AI 与扫描 Pipeline 解耦

禁止在核心采集 Pipeline 中同步等待 AI：

```text
不采用：采集网站 -> 下载 JS -> 调用 LLM -> 等待结果 -> 继续扫描
```

采用：

```text
采集 / 下载 / 解析 / 入库 -> 任务继续执行
                          |
                          +-> 产生数据变化事件
                                   |
                                   v
                            AI 增强调度器
                                   |
                                   v
                            后台按需增强
```

AI 任务失败、超时、限流或模型不可用，不得导致 Scan、Batch 或采集任务失败。

### 决策 C：资产事实与 AI 注释分离

- 规则提取事实写入事实表。
- AI 语义分析写入独立 AIAnnotation / 对应注释表。
- AI 只能补充描述、模块分类、摘要和推断标签。
- AI 不能修改 endpoint、method、parameter、source、hash 等事实字段。
- AI 输出必须保留模型、提示词版本、证据引用、生成时间和置信度。

### 决策 D：先复用当前存储，不为图谱引入新数据库

优先使用现有 SQLite 表和关系表表达资产关系。原始 JS 文件可使用已有文件存储机制；若当前没有，则增加受控本地目录存储与元数据表。不得为了第一版引入独立图数据库或对象存储服务。

---

# 3. 子系统设计

## 3.1 Collection Engine：采集引擎

### 职责

负责授权范围内的资产和网站公开资源采集。复用当前扫描器、adapter、recipe、policy 和 scheduler。

### JS 资源发现范围

第一阶段覆盖：

- HTML 中的外链 `<script src>`。
- 页面内联 JavaScript。
- 已由现有爬虫发现的 JS 请求或响应。
- 页面静态引用的 Chunk 文件。
- 可选的、公开可访问的 Source Map。

第二阶段再考虑补充：

- 静态代码中可识别的动态 Chunk 引用。
- 常见构建产物清单和公开资源 manifest。
- 通过静态内容发现的 WebSocket URL 线索。

### 下载约束

必须配置并执行以下预算：

| 配置 | 建议初始值 | 说明 |
|---|---:|---|
| `max_js_files_per_site` | 300 | 单站最多下载文件数，可配置 |
| `max_js_file_bytes` | 5 MiB | 单文件最大大小 |
| `max_js_total_bytes_per_site` | 50 MiB | 单站累计下载上限 |
| `js_download_timeout` | 15s | 单文件超时 |
| `js_download_concurrency` | 4 | 单站并发下载数 |
| `max_redirects` | 3 | 重定向上限 |
| `max_inline_script_bytes` | 1 MiB | 单页内联脚本总预算 |

上述值是可调默认值，不是不可变常量；必须有配置校验和测试。

### 安全要求

- 仅采集项目授权范围内的目标和允许的静态资源域名。
- 跨域 CDN 是否允许由项目 Scope / Policy 明确控制，不能无条件抓取任意外链。
- 下载器必须校验 URL scheme、重定向目标、DNS 解析结果和最终连接地址，防止 SSRF、DNS Rebinding、访问 loopback、link-local、metadata service 和未授权内网地址。
- 如项目明确授权内网测试，必须通过显式 allowlist 开启，不得改变公网默认安全策略。
- 不执行下载的 JavaScript，不启动浏览器来运行目标脚本。
- 不通过 JS 中提取的 API 地址主动发起 HTTP 请求。
- 下载失败、超限或格式异常时记录状态并跳过，不阻塞其他资源。
- 对压缩文件、异常响应和不可信 Content-Type 做大小及解压限制。

## 3.2 JS Intelligence Engine：静态解析引擎

### 职责

将 HTML、JS、Source Map 等静态内容转化为结构化资产线索。优先复用现有 `api_extract` 和 `internal/extract`，避免另起一套解析器。

### 第一阶段提取内容

| 类别 | 提取内容 | 数据属性 |
|---|---|---|
| Endpoint | URL Path / API 路径 | 静态发现线索 |
| HTTP Method | GET / POST / PUT / DELETE 等 | 仅在代码中明确可识别时填写 |
| Query 参数 | URL 查询参数名 | 参数位置为 query |
| Path 参数 | `:id`、`{id}` 等路径变量 | 参数位置为 path |
| Body 参数 | fetch / axios 等静态对象键名 | 参数位置为 body，需保留来源和置信度 |
| Header 线索 | 代码中显式设置的 Header 名称 | 默认不保存敏感值 |
| 页面路由 | 前端 Router 路由配置 | 与 API Endpoint 分开建模 |
| 第三方服务 | 静态引用的第三方域名或服务 URL | 作为外部依赖线索 |
| WebSocket | 静态出现的 ws / wss 地址 | 只记录地址线索，不连接 |
| Source Map | 公开 Source Map 的路径和映射来源 | 可选采集，受下载预算限制 |

### 解析要求

- 优先 AST 解析，不以大段正则作为唯一实现。
- 兼容常见打包代码和压缩代码；解析失败时允许降级到有限规则提取，并标注 parser / extraction method。
- 覆盖 `fetch()`、`XMLHttpRequest`、常见 axios 调用、URL 构造、路由配置和静态字符串等常见模式。
- 对复杂动态拼接路径，不得猜测出完整 URL；可以保留模板表达式或部分线索，并标记低置信度。
- 参数提取必须保留 `source`、`confidence` 和 `location` 等来源信息。
- 同一 API 被多个 JS、页面或提取器发现时，合并事实，但保留全部来源证据。
- 不应把前端路由误认为服务端 API。

### 敏感信息保护

本项目不是凭据收集工具。对于代码中疑似 Token、Cookie、密码、API Key、私钥等敏感值：

- 不保存明文值，不在 MCP / REST / AI 上下文中回显。
- 仅在产品确有合规需要时记录“发现敏感信息线索”的类型、所在文件和位置，并对值进行不可逆脱敏或只保存安全摘要。
- 不生成可直接用于认证的凭据清单。
- 日志、错误栈、导出文件和 AI Prompt 均不得包含原始敏感值。

## 3.3 Processing Engine：标准化与归并

### 职责

- URL、Host、域名和路径标准化。
- Endpoint 规范化与去重。
- 参数归并和多来源合并。
- 资产与页面、JS、Endpoint、Evidence 的关系建立。
- 采集结果与历史记录匹配。
- 维护稳定的记录 ID 和查询键。

### Endpoint 归一化规则

建议形成稳定 `endpoint_key`，至少基于：

```text
project_id + normalized_host_scope + normalized_path + normalized_method
```

具体是否包含 Host、Base URL 或环境维度，需根据现有数据模型确定。不得仅凭路径将不同主机的接口错误合并。

对于下列情况要分别处理：

- `GET /api/user` 与 `POST /api/user`：不同 Endpoint。
- 相同 Endpoint 在多个 JS 文件中出现：一条事实，多条 Evidence。
- 同一路径但参数不同：Endpoint 可以合并，Parameter 取并集并保留来源。
- 路径模板不同：不要把 `/user/:id` 和 `/user/list` 错误合并。
- 无法确定 Method：允许为空或标记 unknown，不要猜测。

## 3.4 Intelligence Store：统一资产情报库

### 数据分层

| 数据层 | 存储内容 | 典型数据 |
|---|---|---|
| Fact | 确定性事实 | Asset、JSFile、Endpoint、Parameter |
| Evidence | 来源证据 | URL、文件哈希、代码位置、采集时间 |
| Relation | 资产关系 | Page -> JSFile -> Endpoint |
| History | 历史与变化 | 首次发现、最近观察、before/after |
| Annotation | AI 语义注释 | 描述、业务模块、摘要、推断标签 |

### 建议逻辑实体

以下为逻辑模型，实施时必须先对照现有 schema，合并或扩展已有表，不得机械照搬：

| 实体 | 作用 | 关键字段示例 |
|---|---|---|
| Project | 项目与授权范围 | `id`, `scope`, `policy` |
| Asset | 已有资产主实体 | `id`, `project_id`, `asset_type`, `asset_key` |
| WebPage | 页面记录 | `id`, `asset_id`, `url`, `title` |
| JSFile | JS 文件元信息 | `id`, `url`, `sha256`, `size`, `status`, `storage_key` |
| APIEndpoint | API 静态发现记录 | `id`, `project_id`, `host`, `path`, `method`, `endpoint_key` |
| APIParameter | 参数线索 | `id`, `endpoint_id`, `name`, `location`, `type`, `confidence` |
| Evidence | 来源证据 | `id`, `source_type`, `source_url`, `source_hash`, `source_location` |
| AssetRelation | 资产间关系 | `src_id`, `relation_type`, `dst_id` |
| AssetChange | 变化记录 | `id`, `asset_id`, `change_type`, `diff_json`, `created_at` |
| AIAnnotation | AI 补充注释 | `entity_type`, `entity_id`, `annotation_type`, `content_json`, `input_hash`, `model_version` |
| AIJob | 可持久化 AI 任务 | `id`, `job_type`, `dedupe_key`, `status`, `budget`, `retry_count` |

### 来源证据字段

关键发现尽量保留：

- `source_type`：html、inline_js、external_js、sourcemap、crawler_result 等。
- `source_url`：来源页面或文件 URL。
- `source_hash`：对应内容 SHA256。
- `source_location`：代码行列、AST 节点位置或提取位置；无法获取时为空。
- `discovery_method`：static_analysis、crawler 等。
- `parser_version`：解析器版本。
- `discovered_at`：发现时间。
- `confidence`：规则提取置信度，不代表目标可访问性。

### API 事实状态

静态提取的 API 默认状态：

```json
{
  "discovery_status": "discovered",
  "verification_status": "not_verified",
  "discovery_method": "static_analysis"
}
```

本方案不实现 API 可达性验证，因此不得自动把 `not_verified` 改为 `verified`。

## 3.5 Change Engine：增量与历史变化

### JS 增量

```text
获取 JS URL
    -> 下载受限内容
    -> 计算 SHA256
    -> 与历史版本比较
       ├─ Hash 相同：更新 last_seen，复用已有解析结果
       └─ Hash 不同：保存新版本，重新解析该文件
                        -> 对比 Endpoint / Parameter
                        -> 生成变化事件
```

### 资产变化类型

沿用现有 Diff / AssetChange 设计，目标至少包括：

- `new`：首次发现。
- `update`：字段发生变化。
- `removed`：经过连续多轮确认后消失。
- `reappeared`：此前确认消失后再次出现。

不得因单次扫描失败或单轮未观察到资产，就直接认定资产删除。

### Endpoint 变化

至少支持：

- 新增 Endpoint。
- Endpoint 不再出现在当前版本 JS 中（先标记为 not_observed / candidate_removed，不直接当成服务端下线）。
- HTTP Method 线索变化。
- 参数新增、减少或位置变化。
- 来源 JS 文件变化。

注意：静态代码中不再出现某个 Endpoint，只能说明本次采集内容中没有观察到该线索，不能证明服务器端接口已经下线。

---

# 4. AI Intelligence：按需增强系统

## 4.1 AI 的职责

AI 只做确定性程序不擅长或没有必要硬编码的语义工作：

- 对网站、页面和 API 进行业务语义描述。
- 将 Endpoint 归类到用户管理、订单、支付、内容管理等业务模块。
- 对项目资产构成生成自然语言摘要。
- 对增量变化生成简洁说明。
- 根据用户自然语言问题，组织查询条件并调用数据服务。
- 对多条已经结构化的记录进行归纳，不负责替代原始数据采集。

AI 不负责：

- 下载和解析所有 JS。
- 生成或猜测未经证实的 API。
- 验证 Endpoint 是否可访问。
- 执行任何攻击或漏洞验证。
- 覆盖、删除或修改确定性事实。

## 4.2 AI 调用触发策略

| 触发场景 | 默认行为 | 是否调用 AI |
|---|---|---|
| 每次普通资产采集 | 保存事实和证据 | 否 |
| JS Hash 未变化 | 复用解析结果 | 否 |
| 解析结果未变化 | 不重复增强 | 否 |
| 首次出现复杂网站 | 生成站点级摘要，可配置 | 可选 |
| 新增大量 Endpoint | 先规则聚合，再按需批量语义分类 | 可选 |
| 少量 Endpoint 新增 | 先缓存和规则分类 | 通常不调用 |
| JS / Endpoint 重要变化 | 生成变化摘要 | 按策略调用 |
| 内置 AI 用户提问 | 先查数据库，必要时总结 | 按需调用 |
| 外部 MCP 查询 | 默认只返回结构化数据 | 不由 MCP 自动调用 AI |

**核心要求：MCP 查询资产时不得默认触发二次 LLM 调用。** 外部 Agent 自己可以对 XLens 返回的数据进行推理。XLens 只在调用方明确使用 AI 分析类能力，或内部事件策略满足条件时调用自身模型。

## 4.3 AI Enrichment Scheduler

新增或扩展一个可持久化的 AI 增强调度机制：

- AIJob 保存数据库中，支持进程重启恢复。
- 与 Scan Job 队列解耦，不占用采集任务 worker。
- 相同输入和相同任务类型通过 `dedupe_key` 去重。
- 支持 pending、running、completed、failed、cancelled、skipped 等状态。
- 有最大重试次数、指数退避、超时和并发限制。
- AI 队列满、预算耗尽或模型不可用时，标记 skipped / deferred，不影响资产采集。
- 同一实体同一输入哈希只生成一次有效注释。

## 4.4 AI 输入策略：禁止整站 JS 直接喂给模型

默认不把完整 JS Bundle 发送给 LLM。

推荐输入由以下内容组成：

1. 已提取的结构化 Endpoint / Parameter 摘要。
2. 必要的短代码片段或 AST 上下文。
3. 来源页面标题、站点标题等必要元数据。
4. 相关资产的有限摘要。
5. 明确的任务目标和 JSON 输出 Schema。

建议默认上下文限制：

| 配置 | 建议初始值 |
|---|---:|
| 单个语义任务最大输入 Token | 8,000 |
| 单个代码证据片段最大字符数 | 4,000 |
| 单次 Endpoint 批处理数量 | 20 |
| 单个网站一次 AI 分析最多批次 | 10 |
| 单项目 AI 并发 | 2 |
| AI 单次任务超时 | 60s |

所有预算必须可配置；超限时应截断、拆批或跳过，并在结果中说明原因，不能无限扩展上下文。

## 4.5 批量与分层分析

优先采用“先聚合、后理解”的模式：

```text
数百条 Endpoint
    -> 规则按 Host / Path 前缀 / 页面 / JS 文件分组
    -> 去重和提取参数摘要
    -> 只把代表性信息分批送入模型
    -> 保存模块级注释
    -> Endpoint 继承或引用模块注释（需标明推断来源）
```

不要为每个 Endpoint 单独发起一次模型请求。

对大型项目采用分层摘要：

```text
Endpoint / Page 级摘要
       -> Site 级摘要
              -> Project 级摘要
```

每层仅使用下层结构化结果和摘要，不反复读取所有原始数据。

## 4.6 AI 缓存与版本控制

缓存键不能只使用 Endpoint 路径。建议：

```text
cache_key = SHA256(
    annotation_type +
    normalized_input +
    relevant_evidence_hashes +
    prompt_version +
    model_id +
    output_schema_version
)
```

缓存记录至少包含：

- `input_hash`
- `prompt_version`
- `model_id` / `model_version`
- `output_schema_version`
- `created_at`
- `token_input` / `token_output`（模型提供商可用时）
- `status`

当证据、提示词、模型或输出 Schema 发生变化时，才按策略重新生成注释。

## 4.7 AI Annotation 输出格式

模型输出必须使用严格 JSON Schema，示例：

```json
{
  "entity_type": "api_endpoint",
  "entity_id": "endpoint-id",
  "annotation_type": "business_semantics",
  "business_module": "用户管理",
  "description": "该路径从静态代码上下文看，可能用于读取用户资料",
  "labels": ["user", "profile"],
  "confidence": 0.78,
  "evidence_refs": ["evidence-id-1"],
  "limitations": ["仅基于静态代码推断，未验证接口实际行为"]
}
```

要求：

- `confidence` 是 AI 对语义判断的置信度，不是接口有效性或可访问性概率。
- 必须允许 `unknown`、空值和低置信度结果。
- 必须输出证据引用或说明没有足够证据。
- 保存原始响应前先通过 Schema 校验和敏感信息过滤。
- AI 返回非法 JSON 时有限重试，不能影响采集结果。

## 4.8 Token 与成本控制

实现项目级和系统级预算：

- 每日 Token 预算。
- 每个 Scan / Batch 的 AI 预算。
- 单次请求最大输入 Token。
- 单实体最大增强次数。
- 每分钟请求数和并发数。
- 模型优先级和可选降级策略。
- Token 使用量、调用费用（如可计算）和缓存命中率统计。

建议提供以下配置概念：

```yaml
ai:
  enabled: true
  enrichment:
    enabled: true
    mode: on_demand  # on_demand | important_changes | scheduled
    max_concurrency: 2
    max_input_tokens: 8000
    max_output_tokens: 1500
    max_batch_items: 20
    max_daily_tokens_per_project: 100000
    cache_enabled: true
    retry_limit: 2
  query:
    max_result_items: 50
    max_context_tokens: 12000
```

以上是配置结构示意，Agent 应结合现有配置系统和模型提供商接口实现，避免重复引入 AI 配置体系。

---

# 5. 统一 Query Service 与数据服务接口

## 5.1 设计目标

REST API、MCP、内置 AI 工具必须复用同一个 Query Service。

```text
REST Handler ─┐
MCP Tool ──────┼──> Query Service ──> Storage / Repository
Internal AI ──┘
```

Query Service 负责：

- 项目权限和数据范围检查。
- 过滤、排序、分页。
- 字段投影和结果裁剪。
- 关联数据按需展开。
- 统一响应 Schema。
- 查询审计和执行耗时记录。

Handler 不得自行拼接另一套资产业务规则。

## 5.2 建议的 REST API 能力

优先沿用当前 API 路由规范，不要求完全使用下列路径；实际路径应与现有 API 风格保持一致。

| 能力 | 建议接口 | 说明 |
|---|---|---|
| 项目资产概览 | `GET /api/v1/projects/{id}/asset-profile` | 统计资产类型数量和最近更新时间 |
| 资产检索 | `GET /api/v1/assets` | 按项目、类型、关键词和过滤条件检索 |
| 资产详情 | `GET /api/v1/assets/{id}` | 返回单资产事实和摘要 |
| JS 文件列表 | `GET /api/v1/js-files` | 按项目、站点、Hash、时间检索 |
| JS 文件详情 | `GET /api/v1/js-files/{id}` | 返回元信息和有限证据引用，不默认返回大文件内容 |
| API 列表 | `GET /api/v1/endpoints` | 支持 Host、Method、参数、来源和时间过滤 |
| API 详情 | `GET /api/v1/endpoints/{id}` | 返回参数、来源、AI 注释和状态 |
| 资产关系 | `GET /api/v1/asset-relations` | 查询关系边，限制返回数量和深度 |
| 变化查询 | `GET /api/v1/asset-changes` | 查询新增、更新、消失和恢复 |
| AI 注释 | `GET /api/v1/annotations` | 查询已存在的 AI 语义注释 |

## 5.3 统一分页与响应格式

查询必须分页，默认限制结果数量。禁止一次性返回项目全部资产或全部 Endpoint。

推荐响应：

```json
{
  "data": [],
  "pagination": {
    "limit": 50,
    "next_cursor": null,
    "has_more": false
  },
  "summary": {
    "total": 0
  }
}
```

要求：

- 默认 `limit=50`，最大值建议 200；根据现有 API 规范调整。
- 优先采用稳定游标分页，避免大数据 OFFSET 性能问题。
- 支持 `fields` 或等价字段投影，减少不需要的返回字段。
- 支持 `include=evidence,annotations,relations` 等按需展开机制。
- 默认不返回原始 JS 内容、敏感值或大段证据。
- 响应必须包含数据是否经过静态发现、是否验证等状态。

## 5.4 MCP 工具设计

MCP 是给 Agent 使用的数据工具，不应把整库数据塞进 Tool Description 或一次 Tool Response。

建议在现有 MCP 工具体系上增量扩展或整合：

| 工具 | 用途 | 默认返回 |
|---|---|---|
| `asset_profile` | 项目或目标资产概览 | 数量、类型分布、摘要 |
| `search_assets` | 资产检索 | 紧凑记录 + 分页游标 |
| `get_asset_detail` | 获取资产详情 | 单资产字段和来源摘要 |
| `list_js_files` | 查询 JS 文件 | URL、Hash、大小、来源、时间 |
| `list_api_endpoints` | 查询静态提取 API | 路径、Method、参数摘要、来源状态 |
| `get_api_detail` | 获取单个 API 详情 | 参数、Evidence 引用、AI 注释 |
| `search_asset_relations` | 查询资产关系 | 限定深度和数量的关系边 |
| `get_asset_changes` | 查询变更 | 时间范围、类型、摘要、分页 |

如果现有 `recon_start`、`recon_wait`、`recon_status`、`recon_results`、`asset_profile`、`stop` 等工具已经存在，应保持兼容并复用，不要为相同功能再注册重复工具。

### MCP 权限分层

建议将 MCP 能力分为：

- `asset:read`：只读资产查询，作为外部 Agent 默认权限。
- `asset:evidence:read`：读取受控证据摘要，默认关闭或单独授权。
- `scan:manage`：启动、停止或管理扫描，独立权限，不默认赋给外部资产消费者。
- `project:admin`：项目配置和管理，独立权限。

**数据源身份与任务控制身份必须分离。** 外部 Agent 只需要查询资产时，不应该因此获得启动、停止或修改 XLens 扫描任务的权限。

### MCP Tool Description 规范

每个工具描述必须明确：

- 需要什么输入。
- 返回什么字段。
- 是否分页。
- 最大返回数量。
- 数据的发现方式和验证状态。
- 不会执行 API 请求或漏洞验证。
- 如何通过下一次调用继续查询。

---

# 6. 内置 AI 与外部 Agent 的工作流

## 6.1 内置 AI

内置 AI 负责交互和编排，不负责自己直接访问数据库。

典型工作流：

```text
用户：总结项目最近新增的 Web 资产和 API
    -> AI 判断需要查询哪些数据
    -> 调用 asset_profile
    -> 调用 get_asset_changes
    -> 必要时调用 list_api_endpoints
    -> 基于结果生成摘要
```

约束：

- 先用统计和过滤缩小数据范围，再取详情。
- 不允许默认拉取全部项目资产。
- 对用户要求“全部列出”时，使用分页并明确总量。
- 当结果过多时，先给统计与分类，再允许继续查询某一类。
- 不得把 AI 推断描述成采集事实。

## 6.2 外部 Agent

外部 Agent 通过 MCP / REST 读取 XLens 的资产事实。默认不要让 XLens 为每个外部查询再次调用 LLM。

示例流程：

```text
外部 Agent
    -> asset_profile(project_id)
    -> list_api_endpoints(project_id, host, limit=50)
    -> 根据 next_cursor 继续分页
    -> get_api_detail(endpoint_id) 获取需要的证据
    -> 外部 Agent 自行分析
```

XLens 的职责是保证数据准确、字段清晰、来源可靠、分页稳定，而不是决定外部 Agent 的全部推理流程。

## 6.3 资产订阅与变化消费

第一阶段提供基于时间游标的 `get_asset_changes(since, cursor)`。

后续按需支持 Webhook 或 SSE，但不得为了实时通知而引入复杂消息基础设施。现有 notify 机制可继续服务用户通知；Agent 数据消费优先使用可重试的时间游标查询。

---

# 7. 前端产品规划

前端按数据能力逐步呈现，不要在底层模型尚未稳定时先做大量页面。

## 7.1 资产浏览

在现有资产探索界面上增量增加：

- JS 文件视图：URL、Hash、大小、首次/最近发现时间、来源页面、解析状态。
- API Endpoint 视图：Method、Path、Host、参数数量、来源文件数量、发现时间、验证状态。
- 参数详情：名称、位置、类型线索、来源、置信度。
- Evidence 抽屉：来源页面、JS 文件、Hash、代码位置和提取方式。
- 关系视图：页面、JS、API 之间的上下游关系。

## 7.2 AI 注释展示

AI 注释必须与事实字段视觉区分：

- “采集事实”展示规则提取内容。
- “AI 分析”展示语义解释、业务模块和摘要。
- 显示模型生成时间和置信度。
- 显示“基于静态代码推断，未验证”的说明。
- 支持重新生成或清除注释，但不能修改事实记录。

## 7.3 项目 AI 使用情况

建议增加 AI 资源统计：

- 今日调用次数。
- 输入 / 输出 Token。
- 预算使用率。
- 缓存命中率。
- 成功、失败、跳过任务数量。
- 按任务类型、模型和项目统计。

前端不需要第一阶段就做独立复杂的 AI 管理中心，可先放入项目设置或系统设置。

---

# 8. 配置规划

优先扩展现有 YAML 配置，不新增另一套配置文件。

配置示意：

```yaml
js_intelligence:
  enabled: true
  download:
    max_files_per_site: 300
    max_file_bytes: 5242880
    max_total_bytes_per_site: 52428800
    timeout: 15s
    concurrency: 4
    max_redirects: 3
    allow_cross_origin: false
    allow_sourcemap: false
  parser:
    ast_enabled: true
    extract_api: true
    extract_parameters: true
    extract_routes: true
    extract_websocket: true

ai:
  enabled: true
  enrichment:
    enabled: true
    mode: on_demand
    max_concurrency: 2
    max_input_tokens: 8000
    max_output_tokens: 1500
    max_batch_items: 20
    max_daily_tokens_per_project: 100000
    cache_enabled: true
    retry_limit: 2
  query:
    max_result_items: 50
    max_context_tokens: 12000

mcp:
  asset_read:
    enabled: true
    default_limit: 50
    max_limit: 200
    include_evidence_by_default: false
```

说明：这只是目标配置形态。Agent 必须合并到现有 `config` 体系，字段命名和 duration 类型遵循当前项目规范。未配置 AI 时，AI 增强功能自动关闭，但 JS 采集、解析、查询仍可使用。

---

# 9. 实施阶段与 PR 拆分

按阶段交付，不要一次性完成全部功能。每阶段完成后运行完整质量门禁。

## Phase 0：仓库审计与现状映射

**目标：确认真实实现状态，避免重做。**

任务：

- 审计现有模块、数据库、任务模型、配置和工具接口。
- 对照本方案建立功能矩阵：已实现、部分实现、未实现、存在问题。
- 找出现有 JS 提取、Endpoint、Parameter、Evidence、Diff、MCP、AI 的真实代码入口。
- 画出现有数据流和任务流。
- 列出需要 Migration 的最小字段和表变更。
- 给出 PR 顺序、依赖和风险。

交付：`docs/architecture/ai-asset-intelligence-audit.md`。

验收：

- 不修改业务代码。
- 每项判断提供实际代码路径、类型、方法或测试依据。
- 不能仅凭旧路线图的复选框推断完成状态。

## Phase 1：统一资产查询契约

**目标：让内置 AI 和外部 Agent 共用 Query Service。**

任务：

- 梳理现有资产查询 Service 和 Storage Repository。
- 定义统一 DTO / Response Envelope / Pagination / Filter。
- 将当前 MCP 和 REST 查询逐步委托给 Query Service。
- 完成 project_id 权限隔离和字段裁剪。
- 增加稳定游标分页和最大结果数限制。
- 保证现有 API / MCP 向后兼容。

验收：

- REST 和 MCP 对相同查询返回一致的数据集合。
- 超过默认条数时稳定分页。
- 无法跨项目读取资产。
- 查询结果不默认包含大段原始证据或原始文件内容。

## Phase 2：JS 采集与文件版本管理

**目标：形成独立于 AI 的 JS 文件采集能力。**

任务：

- 复用现有网页爬虫结果和站点发现结果。
- 支持从 HTML 提取外链 JS 和 inline JS。
- 支持受限下载、跨域策略、重定向校验和 SSRF 防护。
- 保存 JS 元信息、大小、SHA256、来源、采集时间和状态。
- 对重复 Hash 复用现有文件版本和解析结果。
- 原始 JS 文件放受控文件存储，数据库只保存元信息与 storage key。
- 超限资源要记录 skipped / truncated 等状态。

验收：

- 同一文件内容重复采集不重复保存相同内容副本（可使用内容寻址存储或等价实现）。
- 大文件和异常响应不会导致 OOM 或任务失败。
- 重定向到禁止地址时下载器拒绝请求。
- 不执行下载的 JS。
- 关闭 AI 后仍能完成采集和入库。

## Phase 3：JS AST 解析与 API / 参数数据归一化

**目标：让静态解析结果成为标准资产情报。**

任务：

- 复用并增强当前 `api_extract` / `internal/extract`。
- 支持 inline、external JS 和现有 crawl 输出。
- 增加常见 fetch、axios、XHR、静态 URL 和路由模式解析。
- 增加 query、path、body 参数提取。
- 增加解析器版本、来源、置信度和 Evidence 引用。
- 统一 Endpoint Key 和 Parameter 去重逻辑。
- 明确区分前端路由与 API Endpoint。
- 静态发现统一标记 `not_verified`。
- 敏感值脱敏，不保存可用凭据明文。

验收：

- 无需调用 LLM 就能完成 Endpoint 和参数提取。
- 关闭爬虫时，如果传入已知站点，独立 JS 提取流程仍能工作（遵守项目现有授权和采集策略）。
- 同一 Endpoint 多来源归并为一条事实，多条 Evidence。
- Parser 对不支持语法能够降级或标记失败，不得卡死整个 Scan。
- 测试覆盖压缩 JS、内联 JS、外链 JS、fetch、axios、XHR、动态路径和错误 JS。

## Phase 4：资产关系与增量变化

**目标：从单次结果升级为连续资产情报。**

任务：

- 复用当前 AssetRelation、AssetChange 和 Diff 能力。
- 建立 Page -> JSFile -> Endpoint -> Parameter 的可追溯关系。
- JS Hash 未变化时跳过重新解析。
- JS Hash 变化时仅重新解析变化文件。
- 对 Endpoint / Parameter 集合生成 before/after 差异。
- 处理 first_seen、last_seen、stale、removed、reappeared。
- 只有达到多轮确认条件才将资产标记为 removed。

验收：

- 500 个 JS 中只有 3 个变化时，只重新处理 3 个变化文件。
- 第二次相同采集不会产生重复 Endpoint。
- 单次采集失败不会错误生成 removed。
- Endpoint 来源变化、参数变化和新增记录可查询。

## Phase 5：AI 增强调度器与 Token 管理

**目标：在不影响采集的前提下提供可控的 AI 语义能力。**

任务：

- 复用现有 LLM Provider / AI Service，不新建另一套模型接入层。
- 增加持久化 AIJob 和调度状态。
- 增加 job 去重、缓存、输入 Hash 和 Prompt Version。
- 增加项目级预算、单任务上下文上限、并发、超时和重试。
- 先做规则聚合，再批量送入 LLM。
- 默认只处理用户按需请求或重要变化，不全量分析所有资产。
- 生成 Annotation，与事实表分离。
- AI 故障、超时或预算耗尽不影响资产采集与查询。

验收：

- AI 未配置时核心链路完整可用。
- 同样输入、同样模型和提示词只调用一次（命中缓存）。
- JS Hash 不变不触发重复 AI 分析。
- AI 返回无法校验的结果不会污染事实表。
- 达到预算后新任务被跳过或延迟，采集照常完成。
- 所有 AI 调用有可查询的 Token 和状态记录（无法获取准确 Token 时明确标记估算值）。

## Phase 6：MCP / REST 资产数据源完善

**目标：让其他 Agent 稳定、安全、低 Token 地消费 XLens 数据。**

任务：

- 复用现有 MCP Server 和 Token 体系。
- 增加或整合资产检索、JS 列表、Endpoint 列表、详情、关系和变化查询工具。
- MCP 和 REST 统一调用 Query Service。
- 统一分页、最大返回量、字段投影和 evidence 展开策略。
- 默认只读权限；扫描任务管理能力独立授权。
- 为工具添加准确描述、参数 Schema、返回 Schema 和限制说明。
- 为已有工具保留兼容层，禁止重复注册相同能力。

验收：

- 外部 Agent 可通过 MCP 查询项目资产、JS、API、参数和变化。
- 每次查询只返回必要字段和有限记录。
- 超大数据集可持续分页，不会一次性注入模型上下文。
- 默认只读 Token 无法启动、停止或修改扫描任务。
- MCP e2e 测试覆盖分页、权限隔离、无数据和错误场景。

## Phase 7：内置 AI 工作流与前端呈现

**目标：让用户通过内置 AI 查询资产，同时在 UI 中查看事实与 AI 注释。**

任务：

- 内置 AI 工具调用统一 Query Service。
- 提供项目资产摘要、Endpoint 查询、JS 来源追踪、变化总结等工作流。
- 默认先查询统计，再按需获取详情。
- 新增或完善 JS、Endpoint、Parameter、Evidence 和变化视图。
- AI 注释与确定性事实明确区分。
- 展示 AI 使用统计和预算情况。

验收：

- 常见资产总结工作流不会一次性加载全量数据。
- Endpoint 详情能查看来源 JS 和 Evidence。
- UI 明确区分静态发现与 AI 推断。
- AI 关闭时资产管理 UI 仍能完整使用。

## Phase 8：稳定性、安全与性能验收

**目标：证明增加情报能力后没有破坏现有 XLens。**

任务：

- 大量 JS、超大 Bundle、Source Map、异常响应和重复采集测试。
- SQLite 并发写入、WAL、批量入库和队列恢复测试。
- AI 队列重启、预算耗尽、限流、超时和模型异常测试。
- MCP 大数据分页、权限和跨项目访问测试。
- SSRF、重定向、DNS Rebinding、路径穿越、敏感数据日志泄露测试。
- 长时间扫描、取消、暂停恢复和进程重启恢复。
- 对照现有基准报告，确认原有扫描能力无明显退化。

验收：

- 24 小时运行无卡死、无 OOM、无持续队列堆积。
- 大 JS 不拖死同批其他目标。
- AI 服务不可用时资产收集与数据查询正常。
- 进程重启后 AIJob 和采集任务状态可恢复。
- `make ci`、Go 测试、前端检查、SQLite 集成测试和 MCP e2e 全部通过。
- 单二进制运行方式保持不变。

---

# 10. 关键测试与验收指标

## 10.1 功能指标

| 指标 | 验收要求 |
|---|---|
| JS 来源覆盖 | inline、external、crawler result 均可入库 |
| JS 文件去重 | 内容 Hash 相同可复用版本 |
| Endpoint 去重 | 多来源合并，Evidence 不丢失 |
| Parameter 提取 | query / path / body 至少有对应测试覆盖 |
| 事实状态 | 静态提取默认 not_verified |
| 资产追溯 | Endpoint 可追溯到 JS / Page / Evidence |
| 变化追踪 | 新增、字段更新、消失候选和恢复有测试 |
| AI 隔离 | AI 不可用不影响采集和查询 |
| AI 缓存 | 相同输入不重复调用 |
| MCP 分页 | 大结果集稳定分页 |
| 权限 | 项目隔离与只读 Token 生效 |

## 10.2 Token 成本指标

以下作为第一阶段目标，后续可根据真实数据调整：

- 普通采集：AI 调用次数为 0。
- 相同 Hash 的 JS 重复采集：AI 调用次数为 0。
- 单条普通 Endpoint 入库：AI 调用次数为 0。
- 外部 MCP 普通数据查询：XLens 内部 AI 调用次数为 0。
- 用户发起自然语言总结：按需调用，必须受 Context Budget 限制。
- 批量语义分类：优先批处理，不允许每条 Endpoint 单独请求模型。
- AI 成本、Token 和缓存命中率可观测。

## 10.3 性能与资源指标

- 下载器具备每站、每文件和全局资源预算。
- 解析器具备单文件超时或等价资源限制。
- 大文件处理采用流式或受限读取，避免无界内存分配。
- 数据库写入尽可能批量化，避免每个提取项单独事务。
- 查询默认分页，严禁无界列表查询。
- AI 队列与采集 worker 隔离。

---

# 11. 风险与处理策略

| 风险 | 影响 | 处理方式 |
|---|---|---|
| 大型 JS Bundle | 内存和耗时增加 | 文件大小、总字节、超时和并发预算 |
| 动态拼接 API | 提取不完整或误报 | AST 上下文 + 置信度 + 保留原始表达式，不猜测 |
| 同一 Endpoint 多来源 | 数据重复 | 统一 endpoint_key + Evidence 多来源 |
| AI 幻觉 | 错误描述业务含义 | 注释与事实分离、证据引用、低置信度和 unknown |
| Token 成本失控 | 费用增加 | 仅按需调用、增量 Hash、批处理、缓存和预算 |
| AI 限流或宕机 | 增强队列堆积 | 独立队列、退避、跳过策略，不影响采集 |
| SQLite 写入竞争 | 吞吐下降 | WAL、批量写入、缩短事务、合理限制并发 |
| MCP 返回过大 | 外部 Agent 上下文膨胀 | 默认摘要、字段投影、分页和硬上限 |
| SSRF / 恶意重定向 | 访问未授权地址 | URL 和最终 IP 校验、Scope、redirect 限制 |
| 敏感数据泄漏 | 原始凭据暴露 | 值脱敏、不写日志、不进 AI Prompt、不向 MCP 返回 |
| 误判资产消失 | 产生错误变化报告 | 连续多轮确认和 stale 状态 |
| 重复实现 | 维护成本上升 | Phase 0 审计、复用现有 Service / Adapter / Schema |

---

# 12. 质量门禁

每个 PR 必须满足：

- `make ci` 通过。
- 新增逻辑有单元测试。
- 涉及数据库变更有 Migration 和真实 SQLite 集成测试。
- 涉及 MCP 的变化有 MCP e2e 测试。
- 涉及 REST 的变化有 API 测试。
- 新增配置有默认值、校验、示例配置和文档。
- 没有引入付费 API 或新的外部服务依赖。
- 不破坏 Go + SQLite + 单二进制运行方式。
- 不改变既有 Scan / Batch / Schedule 的基本语义。
- 不把 AI 调用放进同步采集主链路。
- 不增加主动 API 探测、漏洞验证或攻击能力。
- 提供修改前后测试结果和性能影响说明。

---

# 13. 建议的首批 PR

| PR | 内容 | 交付物 |
|---|---|---|
| PR-0 | 代码审计与现状映射 | `ai-asset-intelligence-audit.md` |
| PR-1 | 统一 Query Service 与响应契约 | 共享查询 Service、分页 DTO、权限测试 |
| PR-2 | JS 文件采集、Hash 和元数据存储 | JS Downloader、JSFile Repository、fixture 测试 |
| PR-3 | AST 解析与 API / Parameter 归一化 | Parser、Endpoint、Parameter、Evidence 测试 |
| PR-4 | JS / Endpoint 增量 Diff | Hash 复用、变化事件和历史测试 |
| PR-5 | AIJob、缓存与 Token 预算 | 持久化任务、去重、预算与故障隔离测试 |
| PR-6 | REST / MCP 资产数据源 | 只读工具、分页、鉴权、e2e |
| PR-7 | 内置 AI 工作流与 UI | 工具调用、语义注释、资产详情体验 |
| PR-8 | 性能、安全与长稳 | 压力测试、风险回归、发布验收 |

PR-0 完成前不允许直接进入全面实现。PR-1 到 PR-4 应优先保证确定性资产链路完整；PR-5 之后再逐步引入 AI。

---

# 14. 给 Agent 的第一条执行指令

下面这段可以直接发给代码 Agent：

> 请阅读并执行《XLens AI-Native Asset Intelligence 架构与实施规划方案书》。
>
> **第一步只做仓库审计，不要立即大规模改代码。** 请检查现有 Go + SQLite + 单二进制架构、采集引擎、JS/API 提取、资产数据模型、Evidence、Diff、REST、MCP 和内置 AI 实现，输出 `docs/architecture/ai-asset-intelligence-audit.md`。
>
> 审计报告必须逐项列出：当前实现、代码路径、相关表结构、测试覆盖、与方案目标的差距、建议复用方式。附件中的旧路线图只能作为架构和计划参考，不能用未勾选的任务推断功能已完成，也不能反过来假设仓库完全没有这些能力。
>
> 审计完成后，按照本方案的 PR 顺序逐步实现。每个 PR 先说明影响范围、数据迁移、向后兼容策略和验收用例，再修改代码。已有能力必须复用；不允许平行造轮子。
>
> 严格保持产品边界：XLens 只做授权范围内的信息资产采集、静态解析、标准化、关联、变化跟踪和数据服务。不得增加 API 主动探测、漏洞验证、Exploit、PoC、口令尝试或其他攻击能力。下载到的 JS 不执行，提取出的 API 不请求。
>
> 严格保持 AI 边界：规则采集和解析为主，AI 仅按需增强。采集主流程不得同步等待 LLM；AI 不可用时，采集、解析、入库和查询必须正常工作。原始事实和 AI 注释分开存储，AI 不得修改事实。
>
> 严格保持成本边界：不把完整 JS Bundle 或全量资产数据发送给模型；必须使用 Hash 增量、缓存、批处理、输入上限、Token 预算和持久化 AIJob。普通 MCP 查询只返回结构化数据，不自动触发 LLM。
>
> 保持现有 Go + SQLite + 单二进制方向，不引入 Celery、RabbitMQ、MongoDB、微服务或付费 API。优先使用现有配置、数据库、Service、Adapter、队列、MCP Token 和测试体系。
>
> 每个阶段完成后运行相关测试和 `make ci`，提交实际测试结果。遇到方案与现有代码冲突时，先输出具体冲突和最小兼容方案，不得擅自推翻现有架构。

---

# 15. 最终验收定义

当以下条件全部满足时，视为 XLens AI-Native Asset Intelligence 第一阶段完成：

1. XLens 在 AI 完全关闭时，仍可完成原有资产采集、JS 静态解析、API / 参数提取、资产关联、变化追踪和查询。
2. JS 文件有内容 Hash 和历史版本；未变化文件不会重复解析。
3. Endpoint、Parameter、Page、JSFile 之间具备可追溯 Evidence。
4. 所有静态提取 API 都明确标记为未验证，不触发主动请求。
5. 内置 AI 和外部 Agent 通过同一个 Query Service 访问资产。
6. MCP 具备稳定分页、字段裁剪、项目隔离和只读权限。
7. 外部 MCP 查询不会默认触发 XLens 内部 LLM 调用。
8. AI 只对需要语义理解的数据按需工作，具备缓存、增量、批处理和预算控制。
9. AI 的结论与资产事实分离，且保留证据引用和模型版本。
10. AI 故障、限流或预算耗尽不会影响核心扫描和数据服务。
11. 前端能够查看 JS、Endpoint、Parameter、来源证据、变化及 AI 注释。
12. 整体仍保持 Go + SQLite + 单二进制方向，原有功能与测试通过。

**最终产品形态：XLens 是可信的资产情报数据源；内置 AI 是它的智能交互入口；外部 Agent 可以通过 MCP / REST 把 XLens 当作统一、持续更新、可追溯的资产源。**
