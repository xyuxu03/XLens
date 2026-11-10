# internal/ai/einoadk — 唯一的 Eino 适配层

本包封装 Eino v0.9.23 与 OpenAI 兼容 ChatModel，把 Eino 类型限制在 AI 适配边界内，不让扫描器或 API 依赖 ADK 类型。

## 文件与入口

| 文件 | 职责 |
|---|---|
| `model.go` | `NewOpenAI`：Service Insight 使用的一次性 `Completer`，逐请求应用输出 Token 上限并回传用量 |
| `assist.go` | `NewAssistAgent`：生产单 ChatModelAgent、白名单工具、审批 Interrupt/Resume、迭代与 Token 护栏 |
| `harness_test.go` | Eino Reduction、Summarization、Checkpoint 和基础 OpenAI 协议验证 |
| `assist_test.go` | 真实工具协议与 SQLite 关闭重开后的跨实例审批恢复 |

`NewOpenAI` 和 `NewAgentModel` 构造时不发网络请求，只有 `Complete` 或 Runner 执行才访问用户配置的端点。目前只支持 OpenAI 兼容协议。

## 生产 Agent 约束

- 固定单个 `xlens-bounded-recon` ChatModelAgent，不使用 Supervisor、Subagent、failover 或自动全错误重试。
- 工具只有 `get_asset` 与 `propose_capability`，顺序执行；工具回调由 `internal/ai` 绑定项目与 AIRun。
- `propose_capability` 初次只创建 Proposed Action 并触发 StatefulInterrupt；Resume 仅接受 `approved/rejected`，不会在工具里启动扫描。
- Checkpoint ID 等于服务端 AIRun ID，存储由 SQLite/mem 实现；自定义审批状态使用稳定的 Gob 注册名。
- 每次调查最多 6 次模型迭代，并服从 AIRun 剩余的 20 次调用与 100,000 Token 总预算。
- Runner 使用非流式 Generate；有界 Assist 明确禁用流式路径，避免绕过用量统计。
- 不包含 Bash、文件修改、自由 HTTP、Nuclei 或任意代码执行。

## 恢复保证

审批 Checkpoint 是 Eino 生成的不透明 Gob BLOB。测试会关闭 SQLite，再创建全新的 Repo、OpenAI Model、Agent、Runner 和工具闭包，使用持久化 interrupt ID 恢复；同时验证第二次模型请求包含原工具调用及审批后的工具结果。正常完成后的 Checkpoint 清理由 `internal/ai.Service` 负责。

Reduction、Summarization 与内存 Checkpoint 测试属于能力验证；生产 Assist 当前只装配上述单 Agent 和持久 Checkpoint，不宣称支持任意工具执行中途的精确回放。
