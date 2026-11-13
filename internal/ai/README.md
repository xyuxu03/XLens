# internal/ai — 可选的证据驱动暴露面分析

> 完整设计见 [docs/plans/xlens-eino-adk-ai-integration-plan.md](../../docs/plans/xlens-eino-adk-ai-integration-plan.md)。

本包实现 XLens 的可选 AI 应用层：固定扫描负责产生事实，AI 负责服务理解和有界补测建议。模型不可用时只影响 `/ai/*`，不会阻断扫描。这里没有多 Agent、Bash、自由 HTTP、任意代码执行或资产图写入口。

## 能力

- **Service Insight**：读取一项 `service/webapp/url/certificate` 资产，构造有界证据与 SHA-256 哈希；按证据、provider、model、Prompt 版本缓存。模型输出经严格 JSON 和 EvidenceRef 校验后写为 `verification=inferred` 的 `Insight`，不会覆盖真实指纹。
- **Assist 有界补测**：单个 `ChatModelAgent` 通过 `get_asset` 和 `propose_capability` 两个白名单工具调查。每个 Action 必须人工审批，每轮最多一个、总共最多两轮；审批后才由 `ReconRunner` 复用现有单能力扫描服务。
- **恢复与结果**：Eino Checkpoint 存入 SQLite，Action 保存 interrupt ID、去重键、扫描 ID 和结果摘要。扫描等待由 Go worker 在 Agent 外执行，不消耗模型 Token；取消 AIRun 不会隐式取消已经独立运行的扫描。

## 文件

| 文件 | 职责 |
|---|---|
| `types.go` | AIRun/Insight、基础 Store 和一次性 ChatModel 契约 |
| `config.go` | `ai.runtime` 配置、API Key 只写不读及参数校验 |
| `service.go` | Service Insight、证据边界、缓存、严格输出解析和基础查询 |
| `assist_types.go` | Action、Checkpoint、ReconRunner、AssistAgent 等领域契约 |
| `assist.go` | 提议校验、审批恢复、两轮编排、去重、取消、扫描结果回收 |
| `einoadk/` | 唯一的 Eino/OpenAI 适配层 |

## 硬边界

1. Assist 的项目和 AIRun 由服务端绑定，模型不能改写，跨项目资产和 EvidenceRef 会被拒绝；Chat 是全局会话，工具默认跨项目查询，`recon_start` 由服务端按目标派生或复用项目，模型同样不能指定任意项目。
2. Action 能力仅 `subdomain/resolve/port/web/tls/crawl`，速率仅 `slow/normal`，最多 8 个显式目标；执行适配器另外拒绝 CIDR、IP range、ASN、Nuclei、自由 Pipeline 和 Override。
3. Scope 在提议时通过扫描器 `Estimate` 校验，启动前再次校验；最终仍由现有 executor guard 和 Reducer 保证执行与写图边界。
4. 单 AIRun 最多 20 次模型调用、100,000 Token；单 Agent 每轮最多 6 次迭代，扫描 Action 墙钟上限 15 分钟。
5. AI 只写 `ai_run/ai_insight/ai_action/ai_checkpoint`，资产事实只能由扫描器 Reducer 写回。
6. 按既定产品决策，**目标证据不脱敏**；裁剪只用于 Token 治理。API Key 等 XLens 自身配置秘密仍只写不读。

## 存储与生命周期

Store 同时有 SQLite 和 mem 实现。Checkpoint 是与 AIRun 同 ID 的不透明二进制 BLOB，不使用 JSON 或日志输出。正常完成、失败和取消会清理 Checkpoint；审批中断保留它以便新 Agent/Runner 跨进程恢复。运行中的 Action 在启动时按已保存扫描 ID 接续等待，避免常规恢复重复创建扫描。

## 测试

- Service Insight：缓存、非法 JSON、禁用零调用和模型失败落库。
- Assist：审批前零扫描、重复审批冲突、两轮结果、Scope/去重、拒绝不扫描、等待无模型调用、取消不停止独立扫描。
- Eino/SQLite：真实 OpenAI 工具协议，以及关闭并重开 SQLite 后由全新 Agent/Model/Runner 恢复审批。
- 扫描适配器：工具层与执行层 Scope 校验、危险能力和扩展目标拒绝。
