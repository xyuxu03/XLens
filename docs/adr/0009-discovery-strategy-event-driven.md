# ADR 0009: 事件驱动资产发现——Discovery Strategy 取代 Pipeline 编排

日期: 2026-09-22
状态: 已接受

## 背景

M7 完成后评审产品定位：XLens 的目标是"给人也给 AI（MCP）用的信息搜集与漏洞发现工具"，
而非安全工程师的扫描编排平台。但现有产品面把内部概念全部暴露给用户——47 个 MCP 工具、
9 个 pipeline 模板名、preset、override JSON——用户必须理解引擎才能使用产品。

用户实际想要的模型：

```
Project/Scope → 发现策略（Discovery Strategy）→ 事件 → 能力 → 资产图
        ▲                                              │
        └──────────── 新事件驱动下一步发现 ←────────────┘
```

例如选择"Web 资产发现"，平台自动 子域名 → DNS → HTTP 直探 → 爬取 → Endpoint/API，
证书 SAN 反哺新域名继续扩展；用户和 Agent 只关心资产图结果。

## 决策

1. **Discovery Strategy 是唯一的用户面概念**。5 个内置策略（subdomain / web /
   network / full / tls；vuln 随 D5 落地，见下），`internal/discovery` 注册表以数据
   定义：每个策略 = 一个 pipeline.Template 工厂 + 参数默认值。**不做 DAG 编辑器、
   不做用户自定义规则 DSL**——防平台滑向"工作流编排"（与 ADR 0006 单能力收敛同源）。
2. **事件驱动 = 现有 feedback 机制的泛化，零新调度引擎**。策略物化时给每个"扩展型"
   stage（http/tls/crawl/api…）挂反馈边 + FeedbackPolicy；扩展循环由 scheduler 既有
   `checkFeedback` 驱动：settled 上游产生新记录 → 游标增量重开下游（重启安全）。
   防环四层：游标天然去重（不重复消费）、MaxRounds（深度）、Budget（作业量）、
   scope/egress 扫侧强制（包边界，ADR 0008）。
3. **领域事件复用 scan_event**，零新表：merger 路径每个成功入库的 finding 追加
   `asset_discovered` 事件（含 asset_type/value/source），与既有 stage_feedback 事件
   一起构成发现时间线（SSE 回放、retention 0002 全部免费继承）。
4. **planner 支持显式模板注入**（`Request.Template`）：策略物化产物直接进 Plan，
   内置 pipeline 路径不变（兼容）；scan.Pipeline 记录策略名，`/discoveries` 按
   策略名过滤。
5. **web 策略的"免端口扫描"直探路径**：新 converter `resolve_records_to_probe_targets`
   （resolve 记录 → 80/443/8080/8443 直探）与 `resolve_records_to_tls_hosts`；
   这是"子域名→路径→API 但不扫 port"的关键缺口补齐。
6. **参数收敛进"高级"面板**（用户不可见默认值）：`max_rounds`（反馈深度）、
   `max_jobs_per_stage`（每 stage 反馈预算），严格解析（未知字段 422）。
7. **API 面**：REST `GET /strategies`、`POST/GET /discoveries`（超预算沿用 202 两阶段
   确认）；MCP `discover_assets`（Agent 主入口：目标+策略→自主扩展资产图）、
   `list_strategies`、`list_discoveries`。单能力 MCP 工具（run_dns 等）保留为外科手术
   式入口——自主模式与精确模式并存。
8. **vuln 策略（D5）**：nuclei 在 web 资产上跑精选 tag（unauth/暴露面/默认口令三组），
   "高级"里开放自选 tag——防 Agent 乱打重模板。

## 后果

- 用户/Agent 交互面从"选 pipeline + preset + override"收敛为"选策略（+ 高级参数）"；
- Pipeline/Stage/Converter 全部降级为内部实现，`list_pipelines` 等 MCP 工具保留
  （可观测性）但不再是推荐入口；
- 事件链不可预测性由既有预算机制兜底（展开确认 202 + MaxRounds/Budget）；
- 全失败 stage（所有 job 失败）不产生反馈消费——部分成功（done+failed 混合）会 settle
  为 done 并正常反馈，符合"部分数据可用"语义；
- 后续：D3 REST/MCP 已随本 ADR 落地最小面；D4 前端策略选择器 + 发现时间线页 +
  旧 pipeline 入口隐藏；D5 vuln 策略 tag 预设。

## 修订记录

- 2026-09-22：初版（D1 事件 + D2 策略引擎 + 最小 API 面 + e2e 闭环验证）。
