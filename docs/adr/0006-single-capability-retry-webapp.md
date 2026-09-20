# ADR 0006: 单能力执行、retry/rescan 分离、WebApp 物化、Phase 2 能力预留

日期: 2026-09-20
状态: 已接受

## 背景

架构评审（对照 Scanner Platform 需求）暴露四个需要冻结的语义点，否则会在 M1 之后造成
API 契约或数据模型的 breaking change：

1. "只做 DNS / 只扫端口 / 只做 HTTP" 这类单能力调用，若绕过 Scan 直接执行，就会绕过
   限速器、持久队列、scope 强制与事件流，破坏"可控性优先"。
2. 失败重投与时间点重扫是两种不同意图，混用会让 Observation 时间线失去意义。
3. WebApp 在需求中是资产一等公民，但 `asset.Type` 里没有对应类型，`get_webapp_profile`
   缺乏稳定主键。
4. 参考目录中的 ratelimit / shuffledns / proxify / vulnx 未被纳入设计。

## 决策

1. **单能力执行统一走 `Scan(单 Stage)`**：`run_dns`/`scan_ports`/`probe_http`/`inspect_tls`/
   `crawl_web`/`run_nuclei` 经 planner 物化为单 Stage Scan；在 service/MCP 层叠加可选的
   同步便利层（内部仍是 create_scan + 轮询），**不新增执行路径**。
2. **retry 与 rescan 分离**：
   - `retry_scan`：只把同 Scan 内 `failed|dead` Job 置回 `queued`（`attempt=0`）、重开对应
     Stage，scan_id/进度/事件流连续。
   - `rescan`：复用 TargetSet（或从资产库查询重建）**新建 Scan**，用于时间点对比与增量发现。
3. **WebApp 作为物化资产类型** `asset.TypeWebApp`，`value = canonical origin`
   （`scheme://host[:port]`，去 path/query/fragment）；Finding Merger 在观察到 URL/service
   时 upsert，聚合 title/tech/cdn/waf/status/cert，并与 url/endpoint 建 `belongs_to` 边。
4. **Phase 2 能力预留**（能力名先进注册表，实现后置）：
   - `subdomain_bruteforce`：原生优先（`wordlist × target → dnsx 解析 + 泛解析过滤`），
     shuffledns + massdns 仅作配置门控的可选加速器，避免破坏单二进制形态。
   - `traffic_capture`：基于 proxify 的 MITM 流量捕获，作为 Endpoint/API 提取的最高置信度
     来源与项目级上游出口代理，Phase 2 落地，不进 MVP。
5. **限速实现选型**：底层采用 PD `ratelimit` 库（global/scan 用 `Limiter`，group/host 用
   `MultiLimiter`），替代手写分片桶，消除淘汰竞态风险。
6. **vulnx 不纳入**：与 nuclei 扫描定位重叠，且引入 PD cloud API key 依赖。

## 后果

- 单能力与全量扫描共享同一 planner/scheduler/queue/rate/scope，行为一致、无可绕过路径。
- Observation 时间线可用于"新增/消失/变化"查询；retry 不污染时间线。
- `get_webapp_profile` 具备稳定主键，可承载 first_seen/last_seen 与来源 Scan。
- policy/capability 注册表在 M1 即预留 Phase 2 能力名，后续新增能力不需要 breaking change。
- 代价：单能力调用比"直接跑一次工具"重（一次 Scan 记录 + 一个 Stage + 至少一个 Job），
  但换来统一的持久化、限速与可观测性，符合平台定位。
