# XLens 公网暴露面扫描器 — 开发路线图

> 目标：用 XLens 现有 Go + SQLite + 单二进制架构，完整释放 ProjectDiscovery 能力，做成一个成熟的公网暴露面扫描器，达到 ARL-Next 的效果，但不引入其 Python/Celery/Mongo/微服务架构，也不依赖任何付费 API。
>
> 原则：**先基准、再释放 PD、再隔离、最后打磨体验。** 每一步独立可验收，不追求一次性大改。

---

## 0. 总览

| Sprint | 周期 | 主题 | 退出条件 |
|---|---|---|---|
| S0 | 3–5 天 | 基准与质量护栏 | 同一目标两次跑计数波动 <10%，有基线报告 |
| S1 | 3–4 天 | katana 完整释放 | SPA/JS 端点明显增加，任务不超时/OOM |
| S2 | 4–5 天 | JS/API/参数提取 | 关闭爬虫也能提取 endpoint/param/secret/domain |
| S3 | 3–4 天 | 采集覆盖补齐 | 子域/端口/指纹覆盖提升，失败率不升 |
| S4 | 5–7 天 | Batch/Task + 配额 | 噪声目标不拖死同批其他目标 |
| S5 | 5–7 天 | 资产图谱 + 监控 diff | 新增/变更/消失/恢复可查、可通知 |
| S6 | 5–7 天 | 前端体验 | endpoint/param/secret 可看可筛可导出 |
| S7 | 3–4 天 | MCP/AI 工作流 | AI 4 次调用内完成侦察+取结果 |
| S8 | 5–7 天 | A/B 对标与硬化 | 关键指标不低于基线，长稳通过 |

总计：**8–10 周**（1–2 名开发）。S0/S1 可并行；S2 依赖 S1；S4 依赖 S2；S6 依赖 S2/S4。

---

## S0：基准与质量护栏（3–5 天）

### 目标
先知道“现在差多少”，避免凭感觉堆功能。

### 任务
- [ ] 新建 `cmd/xlens-bench`（dev-only，不进入 release 构建）或 `tools/bench` 脚本。
- [ ] 支持读取 `bench/targets.yaml`（仅授权目标），按策略/速率批量创建扫描。
- [ ] 等待终态，输出 JSON 指标：
  - 子域数、IP 数、开放端口数、服务数、站点数、URL 数
  - endpoint 数、带参数 endpoint 数、secret 数、证书数、指纹数、漏洞数
  - 首结果时间、总耗时、失败任务数、终态率、峰值 RSS
- [ ] 生成 Markdown 对比报告；支持 `--baseline` 与 `--current` 对比。
- [ ] `Makefile` 增加 `bench`（手动执行，不进 CI）。
- [ ] 在 `bench/README.md` 写清目标授权、复现方式、指标口径。

### 代码触点
- 新增 `cmd/xlens-bench/` 或 `tools/bench/`
- `Makefile`
- `bench/README.md`、`bench/targets.example.yaml`

### 验收
- 同一目标连续两次运行，核心计数波动 <10%。
- 报告能明确指出每个目标“缺子域 / 缺端口 / 缺 JS / 缺参数”中的哪一项。
- `make ci` 不受影响。

---

## S1：katana 完整释放（3–4 天）

### 目标
把 katana 已支持、XLens 目前关掉或没暴露的 JS 能力完整打开。

### 任务
- [ ] `capability.CrawlQuery` 增加：
  - `JSCrawl bool`（对应 `-jc`，默认 true）
  - `JSLuice bool`（对应 `-jsl`，默认 false，standard/deep 可选）
  - `XHR bool`（对应 `-xhr`，headless 下默认 true）
  - `AutomaticFormFill bool`（对应 `-aff`，默认 false）
  - `MaxPages int`、`MaxResults int`、`MaxBodyBytes int64`
- [ ] `config.KatanaConfig` 增加对应 yaml 字段与默认值。
- [ ] `policy.CrawlOptions` 增加 overlay 字段（on-only）。
- [ ] `adapter/katana`：
  - 映射 `ScrapeJSResponses` / `ScrapeJSLuiceResponses` / `XhrExtraction` / `AutomaticFormFill`
  - `OnResult` 不再强制要求 `Response != nil`：JS 来源的 Request-only 端点也 emit，标记 `Source=js`
  - `MaxDomainPages`、结果上限、`BodyReadSize` 全部来自配置
  - headless 缺失 Chrome 时回退标准爬虫（已有逻辑，补测试）
- [ ] `recon/recipe.go`：
  - quick：`JSCrawl=true`、`JSLuice=false`、`Headless=false`
  - standard：`JSCrawl=true`、`FormExtraction=true`、`XHR=true`（headless 时）、`JSLuice` 可选
  - deep：standard + `Headless=true`（可选）+ `JSLuice=true`（有预算）
- [ ] 测试：本地 fixture 提供 inline JS、external JS、SPA 路由、无 Response 的 fetch 端点。

### 代码触点
`internal/capability/scan.go`、`internal/config/config.go`、`internal/scanner/policy/policy.go`、`internal/adapter/katana/adapter.go`、`internal/recon/recipe.go`、`xlens.example.yaml`。

### 验收
- SPA fixture 的 endpoint 数比当前增加。
- 无 Response 的 JS 端点能进入结果。
- 大 JS/bundle 不导致任务超时；超限时降级而非失败。
- headless 无 Chrome 时任务仍成功（自动回退）。

---

## S2：JS/API/参数提取（4–5 天）

### 目标
让 JS/API 提取不依赖“爬虫恰好抓到”，并补齐参数。

### 任务
- [ ] 复用 `api_extract`，增加 `Sites []string` 输入（等价独立 `js_extract`）：
  - 对每个存活 Web 根，抓 HTML、inline script、外链 JS、source map（可选）
  - 有界：每站 JS 数、单文件字节、总字节、超时
  - 不要求先有 crawl records
- [ ] `internal/extract/js.go` 增强：
  - `fetch(url, {body: JSON.stringify({a,b})})` → body 参数
  - `axios.post(url, {a,b})` → body 参数
  - path 参数（`:id`、`{id}`）
  - URL query 参数
- [ ] `ExtractParam` 增加 `Source` 与 `Confidence`；`merge` 保留多来源。
- [ ] `recon/recipe.go` 顺序固定：`http/san_http → api_extract(sites) → crawl`，或 `crawl` 后再补一次 `api_extract(sites)`，确保覆盖。
- [ ] 测试：fixture 同时覆盖 inline JS、外部 JS、POST body、axios、path 参数、GraphQL/OpenAPI。
- [ ] 结果接入资产页签（可先仅后端 + API，UI 在 S6）。

### 代码触点
`internal/capability/extract.go`、`internal/extract/{js,form,domains,secrets,extract}.go`、`internal/adapter/apiextract/adapter.go`、`internal/scanner/exec/exec.go`、`internal/scanner/pipeline/contract.go`、`internal/recon/recipe.go`。

### 验收
- 关闭 crawl 时，仍能提取 endpoint/param/secret/domain。
- 同一端点多来源合并为一条，params 取并集。
- 提取受预算约束，不因单站大 JS 卡死。

---

## S3：采集覆盖补齐（3–4 天）

### 目标
把公网暴露面相关 PD 能力释放到默认策略。

### 任务
- [ ] subfinder：all keyless sources + recursive；provider config 可选；无 Key 不报错。
- [ ] dnsx：wildcard、CNAME、resolvers、批量阈值。
- [ ] naabu：端口 preset（common/top1000/full）、排除 CDN、rate/retries；服务版本作为可选（升级 naabu 或后续 nmap adapter，不阻塞）。
- [ ] httpx：tech-detect（已默认）、TLS、favicon、JARM、CDN、响应头。
- [ ] tlsx：SAN/CN、JARM。
- [ ] nuclei：template dirs、tags、severity、rate；保留模板管理页。
- [ ] 默认策略调整：standard 打开公网常用项，quick 保持轻量，deep 打开 headless/JSLuice。
- [ ] 更新 `xlens.example.yaml` 注释。

### 代码触点
`internal/config/config.go`、`internal/adapter/{subfinder,dnsx,naabu,httpx,tlsx,nuclei}/`、`internal/scanner/policy/presets.go`、`internal/recon/recipe.go`、`xlens.example.yaml`。

### 验收
- 基准目标子域/端口/指纹计数提升或持平。
- 无 Key 环境默认配置可跑。
- 失败率不高于 S0 基线。

---

## S4：Batch/Task + 单目标隔离（5–7 天）

### 目标
一个 Batch 包含多个独立 Task；一个噪声目标不拖死整批。

### 任务
- [ ] Migration `0022_scan_batch.sql`：
  - `scan_batch(id, project_id, name, strategy, preset, status, target_count, summary_json, created_at, finished_at)`
  - `scans.batch_id` + 索引
- [ ] `BatchService`：
  - 创建 Batch，按“主目标”拆分，每个目标一个 Scan
  - Batch 状态由子 Scan 聚合（pending/running/partial/completed/failed/cancelled）
  - Batch 结果按类型聚合
- [ ] API：`/api/v1/batches`、`/batches/:id`、`/batches/:id/results`、`/batches/:id/stop`
- [ ] MCP：`recon_start` 多目标返回 batch run_id；`recon_status/results/stop` 支持 batch；单目标保持 scan 兼容。
- [ ] per-Scan 配额：`max_concurrent_jobs`、`max_requests`、`max_runtime`。
- [ ] scheduler：evaluate 时限制每 Scan 活跃 job 数；避免一个大目标占满队列。
- [ ] 测试：
  - 两个目标，一个大量泛解析/超时，另一个正常完成
  - 取消 Batch 中一个 Scan，不影响其他
  - Batch 终态聚合正确
  - 迁移可回滚

### 代码触点
`internal/storage/migrations/0022_scan_batch.sql`、`internal/scanner/model/model.go`、`internal/storage/*`、`internal/service/batch.go`、`internal/service/scan.go`、`internal/api/router.go`、`internal/mcp/{catalog,tools_recon}.go`。

### 验收
- 噪声目标不阻塞同 Batch 其他目标进入终态。
- Batch 停止/恢复语义清晰；单 Scan 操作仍可用。
- 现有单目标 API/MCP 向后兼容。

---

## S5：资产图谱 + 监控 diff v2（5–7 天）

### 目标
从“新增资产”升级为完整变更追踪。

### 任务
- [ ] Migration `0023_asset_changes.sql`：
  - `asset_changes(id, project_id, schedule_id, scan_id, asset_type, asset_key, change_type, diff_json, created_at)`
  - `assets` 若缺则补 `first_seen_scan_id`、`last_seen_scan_id`、`source`、`confidence`
  - `scan_schedule.last_scan_id`、`last_change_at`（若缺）
- [ ] Diff 服务：
  - 每条 monitor 自己的基线（上次快照）
  - `new/update/removed/reappeared`
  - `removed` 连续 N 轮未见才确认（默认 2–3）
  - 字段级 before/after
- [ ] API：`/schedules/:id/changes`、`/asset-changes?since=`。
- [ ] 通知：复用 `internal/notify`，按变更类型/严重度过滤。
- [ ] 测试：新增、字段变更、消失后恢复、单次失败不误报。

### 代码触点
`internal/storage/migrations/0023_asset_changes.sql`、`internal/service/{diff,schedule,notification}.go`、`internal/core/asset/*`、`internal/api/router.go`。

### 验收
- 同一目标两轮扫描，第二轮 new=0。
- 修改标题产生一条 update，diff 含 before/after。
- 目标下线两轮后才 removed。
- 通知可开关、可按类型过滤。

---

## S6：前端体验（5–7 天）

### 目标
让 endpoint/param/secret/变更可看、可筛、可导出。

### 任务
- [ ] 资产页签扩展：`endpoint`、`param`（可嵌在 endpoint 详情）、`secret`、`js source`。
- [ ] Endpoint 详情抽屉：方法、路径、参数（query/body/path/header）、来源、置信度、auth_required、可达性。
- [ ] Secret 详情：类型、来源、上下文、风险。
- [ ] 任务详情：Batch 内多目标进度；阶段时间线保留；错误展示。
- [ ] 监控页：变更列表（new/update/removed），筛选时间/类型/目标。
- [ ] 导出：按页签 CSV/JSON。
- [ ] 空状态/错误状态/加载状态统一。
- [ ] 前端测试：关键筛选、详情抽屉、导出。

### 代码触点
`web/src/components/custom/asset/{asset-explorer.vue,catalog.ts,asset-query.ts}`、`web/src/views/scan-detail/[id].vue`、`web/src/views/schedules/index.vue`、`web/src/service/api/*`、`web/src/typings/api/*`。

### 验收
- 从任务详情到 endpoint 参数不超过 2 次点击。
- endpoint/secret 可按来源、方法、参数名筛选。
- 变更页能区分新增/变更/消失。

---

## S7：MCP/AI 工作流（3–4 天）

### 目标
AI 用 4 次以内调用完成一次公网侦察。

### 任务
- [ ] 保持 `/mcp/core` 六工具：`recon_start/wait/status/results/asset_profile/stop`。
- [ ] `recon_start` 多目标 → Batch；返回 `run_id` 与预计目标数。
- [ ] `recon_results` 支持 `type=site|endpoint|param|secret|vuln|cert`，分页信封 + 紧凑值。
- [ ] `asset_profile` 返回 endpoint/param/secret 摘要。
- [ ] `/mcp` advanced 的 `capability_run` 支持 `api_extract(sites)`。
- [ ] 工具策略/审计/速率限制沿用现有 Token 模型。
- [ ] 文档：3 条标准工作流（快速侦察、深度 Web、单能力调用）。
- [ ] 测试：MCP e2e，AI 调用次数 ≤4。

### 代码触点
`internal/mcp/{catalog,tools_recon,tools_query}.go`、`internal/auth/mcp_token.go`、`docs/`、README。

### 验收
- `recon_start → recon_wait → recon_results → asset_profile` 可完成目标。
- 不需要 AI 理解 Project/Pipeline/DAG/Stage。
- 结果过滤准确、分页稳定。

---

## S8：A/B 对标与硬化（5–7 天）

### 目标
用数据证明“达到或超过 ARL-Next”，并完成稳定性收口。

### 任务
- [ ] 同环境 A/B：同目标、同网络、同时间窗；对比 S0 指标。
- [ ] 只补基准证明缺的项，不盲目加功能。
- [ ] 长稳：24h 扫描；每个阶段暂停/恢复/取消；进程重启恢复；无卡死/重复。
- [ ] 资源：大 CIDR、大字典、大 JS、SPA、泛解析、CDN 场景。
- [ ] 安全回归：SSRF、CSV 注入、压缩包路径穿越、下载票据、限流、鉴权。
- [ ] 文档/运行手册/发布检查表。
- [ ] `make ci` 全绿；Release 单二进制可裸跑。

### 验收
- 覆盖率不低于基线；误报不高于基线；失败率/终态率优于基线。
- 24h 长稳无卡死、无 OOM、无重复结果。
- 单二进制 + 默认配置可跑。

---

## 质量门禁（每个 PR 必须满足）

- [ ] `make ci` 通过（Go lint/test/build + web typecheck/lint/test/build）。
- [ ] 新增/修改逻辑有单测；涉及持久化有真实 SQLite 集成测试；涉及 MCP 有 e2e。
- [ ] 不引入付费依赖；不引入新的外部服务。
- [ ] 默认配置可运行；单二进制仍可裸跑。
- [ ] 更新 `xlens.example.yaml` 与相关 README。
- [ ] 有 before/after 指标或明确的行为说明。

---

## 第一批 PR（建议直接开工）

1. **PR-1 S0**：`cmd/xlens-bench` + 基线报告 + Makefile。
2. **PR-2 S1**：katana 配置/适配器扩展 + Request-only 端点 + 测试。
3. **PR-3 S2**：`api_extract(sites)` + 参数提取 + fixture 测试。
4. **PR-4 S1/S2**：recipe/policy 默认值调整 + 配置样例。
5. **PR-5 S4**：Batch 迁移 + service + API/MCP + 隔离测试。

---

## 风险与对策

| 风险 | 对策 |
|---|---|
| JSLuice 大 bundle 阻塞/OOM | 单文件/总字节/超时预算；超限降级，不影响 `-jc` |
| headless 无 Chrome | 自动回退标准爬虫；不阻塞任务 |
| SQLite 并发写压力 | WAL、批量写、per-scan 配额；必要时限制并发 Scan |
| Batch 聚合复杂 | Batch 只做分组/汇总，不参与执行 |
| diff 误报 | 连续 N 轮确认 + 忽略字段列表 + 人工抑制 |
| 覆盖提升不明显 | 以 S0 基准为准，只补证明缺的项 |
| UI 范围膨胀 | 先做 endpoint/param/secret/变更四个页签 |

---

## 明确不做

- 不引入 fscan（内网工具，不属于公网暴露面主链）。
- 不做企业 ICP/OSINT（后续可选，不影响主线）。
- 不引入 Celery/RabbitMQ/Mongo/微服务。
- 不把 AI 爬取当主引擎。
- 不买 FOFA/Quake/Hunter/Wappalyzer API。
- 不复制 ARL-Next 的 Python/PoC/双表模型。
- 不先做 UI 再做覆盖。
