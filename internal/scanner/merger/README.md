# internal/scanner/merger — 发现的唯一入库路径

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；仓库总览见 [README.md](../../../README.md)。
> 任何来源的 `asset.Finding`（包括关系边的目标）都必须经过本包；绕过它直接调用 `asset.Graph` 会破坏范围/出口策略与观察时间线。

## Summary

merger 是所有发现的唯一入库路径，顺序固定为：范围与出口判定 → 规范化并 upsert 资产与关系边（委托 `asset.Graph.Ingest`）→ Endpoint 额外 upsert 规范化端点表 → 追加 `model.Observation`。它同时提供 `Scope`（项目白名单：域名与 CIDR）与 `EgressPolicy`（IP 出口策略，默认拒绝云元数据、默认允许私网）。它明确不执行能力、不读队列、不产生发现；只决定“这条发现能不能落库、落成什么状态”。对外最重要的是 `Merger.Process`、`NewScope`、`DefaultEgress`。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| merger.go | `Store` 接口、`Config`、`Merger`、`New`/`WithClock`/`Process`、共享的 `accept` 判定门与 `endpointFrom`、`DefaultState` |
| batch.go | `PrepareBatch`（微批校验+批内合并）、`PreparedBatch`、与单写 upsert 语义一致的 `batchCollector` |
| scope.go | `Scope`/`NewScope` 与 `Empty`/`InScope`/`Domains`/`CIDRs`/`ContainsPrefix`：域名后缀、CIDR 包含、endpoint 的 “METHOD URL” 解析 |
| egress.go | `EgressPolicy`/`DefaultEgress`/`Allowed`：allow/deny CIDR、元数据地址、可选私网拒绝 |

## 对外契约（Use this package）

- `New(store Store, cfg Config, log *slog.Logger) *Merger`：`cfg.Egress` 为 nil 时使用 `DefaultEgress()`；`cfg.Enforcement` 为空时取 `Strict`。`Config{ProjectID, ScanID, StageID, Capability, Scope, Enforcement, Egress}`。`Store` 要求 `asset.Store`（`UpsertAsset`/`UpsertEdge`）、`model.EndpointStore`（`UpsertEndpoint`）与 `RecordObservation`。
- `(*Merger).Process(ctx, f asset.Finding) (bool, error)`：返回 `false, nil` 表示被策略丢弃（非错误）；`true, nil` 表示已入库；存储错误原样返回。判定顺序：先算 `Scope.InScope`；若发现携带 IP 且 `Egress.Allowed` 为 false 且不是“显式在范围内”，则 Warn 日志后丢弃；不在范围内时 `Strict` 丢弃、`Detect` 追加 `out_of_scope` 标签继续。随后 `graph.Ingest` 完成规范化与资产/边 upsert，`TypeEndpoint` 再写端点表，最后写 observation。
- `(*Merger).PrepareBatch(batch []asset.Finding) (*PreparedBatch, error)`：微批入库的校验与合并阶段（worker emit 缓冲窗口 flush 时调用）——逐条执行与 `Process` 完全相同的 scope/egress/reducer 判定与 Content 证据要求，再把批内同 `(type,value)` 的发现合并成一次 upsert（attrs 右键优先、tags 并集、非空 source 覆盖、first_seen 保留、last_seen 刷新），observation 按 (scan,stage,subject,state) 合并。**不做任何持久化**：调用方用存储层事务化批写面（storage 的 `WriteFindingBatch`，一个 flush 一个 PostgreSQL 事务）或对无批写的 store 顺序回放单条接口。任一发现非法（空 Content 正文、normalize 失败）整个 flush 失败且零写入——全批原子，拒绝半批状态。
- `NewScope(domains, cidrs []string) (*Scope, error)`：域名小写去尾点，CIDR 解析失败返回错误。`(*Scope).InScope(t asset.Type, value string) bool` 对域名/子域做后缀匹配，对 IP/Port/Service/CIDR 做前缀包含，对 URL/WebApp/Endpoint 先抽主机；`Empty()` 的 scope 允许一切。`ContainsPrefix` 供扫描侧守卫判断 CIDR 是否完整落入范围。
- `DefaultEgress() *EgressPolicy`：`DenyPrivate=false`、`DenyMetadata=true`。`(*EgressPolicy).Allowed(ip netip.Addr) bool` 顺序为：allow CIDR 命中即允许 → deny CIDR 命中即拒绝 → 元数据地址拒绝 → 可选私网/回环/链路本地/多播/未指定拒绝；nil 策略允许一切。

`Process` 内部固定五步：

1. 计算 `inScope = cfg.Scope.InScope(f.Type, f.Value)`；`Scope` 为 nil 时 `Empty()` 视为不限制。
2. 若发现能抽出 IP（`TypeIP`、`TypePort`、`TypeService`、`TypeCIDR`），且出口策略拒绝、且不是“显式范围命中”，记 Warn 并返回 `(false, nil)`。
3. 不在范围内：`Strict` 返回 `(false, nil)`；`Detect` 追加 `out_of_scope` 标签继续。
4. 调 `asset.Graph.Ingest`：`Normalize` 资产值、`UpsertAsset`、逐条关系 `UpsertEdge`（关系目标也 upsert 为资产）。
5. `TypeEndpoint` 额外 `upsertEndpoint`；随后写 `model.Observation`（状态由 `DefaultState` 决定，主体取 Graph 归一化后的资产）。

`Config` 里有两个容易忽略的字段：`Enforcement` 取 `Strict` 与 `Detect` 两个常量之一，构造函数在空值时补 `Strict`；`Process` 只把 `== Strict` 视为严格模式，其他任何字符串都按 `Detect` 处理，所以不要传未知值。`StageID`/`Capability` 只用于 observation 的来源标注，不影响范围判定。

`DefaultState(t asset.Type) string` 的映射是：`port → "open"`，`url`/`service`/`webapp`/`ip`/`subdomain`/`domain → "alive"`，其余类型（技术、证书、ASN、CDN、漏洞、端点、密钥等）→ `"present"`。观察记录因此不是“扫描结果”，而是“该主体在本次扫描中被观察到的状态”。

Endpoint 的补充规则：`f.Value` 形如 `"METHOD URL"`；拆分后若没有 URL，则把整串当 URL、方法回退 `GET`。`status_code` 从 attrs 读取，401/403 置 `AuthRequired=true`，`source` 与 `confidence` 分别回退到 `f.Source` 与 `"candidate"`，`params` 经 JSON 往返写入结构化字段。

Scope 的判定细节：只配置域名时，IP/端口/服务不做 CIDR 限制（它们被视为域名的解析结果）；只配置 CIDR 时，域名/子域不做限制（无法用前缀评估）；URL/WebApp/Endpoint 先抽 host 再按 IP 或域名规则判定；ASN/技术/证书/CDN/WAF/漏洞等“属性型”资产默认在范围内。

写侧与扫描侧的策略顺序不同，这是有意设计：

- merger 的 `EgressPolicy.Allowed` 是“allow-list 优先”：显式允许的地址即使落在 deny 段也放行，适合表达操作者对某个目标的明确授权。
- `internal/scanner/exec` 的扫描侧守卫是“deny 优先”：显式拒绝总是赢，安全优先于便利，避免未展开的私网 CIDR 在发包边界漏出。
- 两侧都遵循“显式 scope 命中可以覆盖默认私网安全网”，但 merger 只有在 `Scope` 非空且确实包含该主体时才给豁免；空 scope 不构成豁免。

## 状态与生命周期

`Merger` 是每次扫描/每个作业按 `Config` 构造的短生命周期对象，持有 store、`*asset.Graph`、配置、时钟与 logger；没有 goroutine、定时器或文件。`Scope`/`EgressPolicy` 是不可变值（构造后只读），可在作业间共享。持久状态落在 `asset.Store`、`model.EndpointStore` 与 observation 表。

本包不在 `Merger` 内部加锁：生产路径由 `service.NewEmitFactory` 为每个作业新建一个实例，天然隔离；若调用方共享同一个实例并并发 `Process`，安全性取决于 `Store` 实现（PostgreSQL 仓储保证写入安全）。observation 使用随机 UUID，不具备 upsert 幂等性，这也是 `Process` 中途失败后重试会产生额外观察行的原因。

## 不变量

1. 所有发现都必须经过 `Process`：emit 工厂、测试与任何新入口都不得绕过它直接 `UpsertAsset`，否则范围/出口策略与发现时间线失效。
2. 显式范围优先于出口安全网：目标在项目 scope 内时，即使解析到私网也允许（授权测试的主要场景）；范围外的私网/元数据地址仍被拒绝。
3. 空 scope 不是“操作者意图”：它不提供 `explicitlyScoped` 豁免，出口策略仍然生效。
4. 丢弃不是错误：策略丢弃返回 `(false, nil)`，让作业继续；只有存储失败才返回 error 触发重试。
5. `Strict` 模式丢弃越界发现，`Detect` 模式保留并打 `out_of_scope` 标签；二者语义不可混用。
6. Endpoint 资产必须同时写规范化端点表，键为 (project, method, url)，`status_code` 为 401/403 时 `AuthRequired=true`。
7. 观察记录必须保留来源三元组 `ScanID`/`StageID`/`Capability`：它把资产状态回溯到具体阶段与能力，删掉任何一项都会削弱审计与重扫对比。
8. `Scope` 与 `EgressPolicy` 构造后只读；不要在扫描运行期原地修改，否则并发作业会看到不一致的策略。

## 依赖

- 出：`internal/core/asset`（`Finding`/`Graph.Ingest`/类型常量）、`internal/scanner/model`（`Observation`/`Endpoint`/`EndpointStore`）。
- 入：`internal/service`（`NewEmitFactory` 为每个作业构造 Merger）、`internal/scanner/exec`（复用 `Scope`/`EgressPolicy`/`DefaultEgress` 做扫描侧守卫）；测试使用 `internal/storage/storagetest`。
- 红线：depguard 未对本包设专门规则；工程约定是只依赖 core/asset 与 model，不 import 适配器、API/MCP 或 service。当前非测试源码已满足。

## 失败模式与日志

- 出口丢弃：`slog.Warn("finding dropped by egress policy (set egress.deny_private=false or widen scope to allow it)", "type", ..., "value", ..., "ip", ...)`；这是“0 资产且无报错”的主要排查入口。
- 范围丢弃：`slog.Debug("finding dropped out of scope", ...)`；生产日志级别下不可见，属预期。
- 调用方若发现“发现数不增”，先确认 `Process` 的返回值：`(false, nil)` 是策略丢弃而非失败；再检查 scope 是否为空、项目出口策略是否 `deny_private`。
- 存储层返回的 `ErrNotFound` 不特殊处理，直接作为错误上抛；merger 不区分“项目不存在”和“写入失败”。
- 关系目标规范化失败：由 `asset.Graph` 记 `slog.Warn("skip invalid relation target", ...)`，主资产仍入库。
- 资产 upsert、端点 upsert、observation 写入失败会中断 `Process` 并返回 error，worker 据此重试整条发现。
- `Normalize` 对非法资产值（空值、非法 URL、无法解析的 CIDR）会返回错误，`Process` 随之失败；关系目标非法时只跳过该边，主资产仍然入库。
- 观察写入失败时资产可能已经落库；因为资产 upsert 幂等，重试是安全的，但会出现“资产已存在、观察缺失”的短暂窗口。

## 测试

- `merger_test.go`：域名/CIDR 范围匹配、Strict 丢弃、Detect 打标、私网出口丢弃、observation 与边落库、Endpoint 的 `AuthRequired`。使用内存 store，不依赖网络。
- 建议补：空 scope 下私网发现应被出口策略拒绝（验证 `explicitlyScoped` 不被空 scope 触发）、Endpoint 方法/URL 拆分边界、关系目标非法时主资产仍入库。

## 已知限制与技术债

- `Process` 不是事务：资产/边 upsert、端点 upsert、observation 是三次独立写入；中途失败会留下部分数据，重试依赖各写入的幂等性（观察记录会新增一行）。
- 关系边目标只 upsert 资产与边，不单独写 observation；时间线只记录发现主体。
- `intAttr` 只识别 `int` 与 `float64`，其他数值类型（如 `json.Number`）会被忽略。
- `DefaultEgress` 默认允许私网是产品决策；若项目未配置 scope 又未设 `deny_private`，私网目标仍可被写入，需要部署侧明确范围。
- `Scope.InScope` 对未知资产类型默认返回 true；新增资产类型若需要范围约束，必须同步扩展该 switch，否则会被静默放行。
- 包的 `Store` 接口要求 `RecordObservation`，但 `asset.Store` 只负责资产/边；实现方必须同时满足三组接口，测试替身容易漏实现某组而编译失败。
- `Process` 没有批量接口：每条发现一次资产写入 + 一次观察写入，高发现量扫描的写放大由存储层承担，后续可考虑按作业批量提交。
- 端点表的 `FirstSeen`/`LastSeen` 每次 upsert 都传当前时间，实际“首次”语义依赖存储层的 merge 逻辑，而非本包计算。

## 延伸阅读

- [../exec/README.md](../exec/README.md)、[../reduce/README.md](../reduce/README.md)、[../../core/asset/README.md](../../core/asset/README.md)
- [../model/README.md](../model/README.md)、[../../../docs/module-map.md](../../../docs/module-map.md)
