# ADR 0004: Stage 强类型输入/输出契约 + 展开预估预算

日期: 2026-09-20
状态: 已接受

## 背景

两个约束决定编排模型的设计：
1) Stage 输入若采用自由谓词（`where`/tags 拼查询），本质是半成品查询 DSL，
   会把业务判断（如 port→http 的 scheme 启发）泄漏进配置；非结构化的目标字符串
   也无法承载 httpx/tlsx/nuclei 所需的结构化输入。
2) ASN/CIDR/IP Range 展开可能产生几十万目标，仅有事后 `max_targets` 兜底不够，
   必须在任务创建前预估并显式确认。

## 决策

1. **能力声明强类型契约**：每个 capability 声明 `Contract{Input InputKind, Output []asset.Type}`；
   Stage 之间用**显式 Converter** 连接（如 `PortRecord→ProbeTarget` 含 scheme 启发），
   Converter 注册、可单测。Stage 输入来源仅两种：TargetSet 切片 / 上游 Stage 产出记录
   （资产库是其中一种 Provider）。**禁止自由 where 谓词**。
2. **Job 强类型输入**：`Job{InputKind string, Inputs json.RawMessage}`，
   Executor 在 adapter 边界把强类型 Inputs 翻译为 PD 原生形态
   （naabu 收 ip/cidr 字符串、tlsx 收 host:port、httpx 收 url/host）。
   内部强类型，外部不强行抽象 PD 原生参数。
   Job 去重键 `hash(stage_id, canonical(inputs))`。
3. **展开预估 + 两阶段确认**：planner 对可展开目标（asn/cidr/ip_range）先产出
   `ExpansionEstimate{targets, addresses, prefixes, est_duration, exceeds}`；
   `create_scan` 在 `exceeds && !confirm` 时**不建 Scan**，返回 estimate 要求显式确认
   或收窄范围。预算维度：max_targets / max_addresses / max_prefixes。
4. **API Discovery 拆为提取器注册表**（OpenAPI/GraphQL introspection/Katana/JS 静态/
   HTML form/响应特征），candidate 携带 `Source`+`Confidence`；只有可达的 spec 是权威来源。

## 后果

- 编排逻辑从"配置拼接"变为"类型化代码路径"，可测试、可评审、重构安全。
- 大目标展开在写入任何任务前被拦截，避免 Agent 一次调用生成数十万目标。
- 代价：新增 Stage 类型需注册 Contract/Converter（这是刻意的类型安全约束）。
