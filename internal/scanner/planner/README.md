# internal/scanner/planner — 目标 + 策略 + 模板 → 具体扫描计划

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；仓库总览见 [README.md](../../../README.md)。
> 本包是纯计算层：不做 IO、不访问存储、不发网络请求，也不执行阶段；CIDR 数学、时钟与 ID 生成全部由接口/函数注入。

## Summary

本包把已解析的目标列表、解析后的 `policy.ScanPolicy` 和管道模板物化成可直接持久化的计划：`model.Scan`、按模板顺序生成的 `model.Stage` DAG、扩展后的 `model.Target` 列表与 `model.TargetSet`。在真正创建扫描之前，它先产出 `ExpansionEstimate` 评估目标/地址/前缀规模；当估算超出策略预算或包含需要运行时解析的 ASN 目标时，要求调用方二次确认（`Confirm`）。最重要的入口是 `Planner.Plan`、`Estimate`、`ExpansionEstimate.RequiresConfirmation` 与 `ShardCIDR`。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| planner.go | `Request`/`Plan`/`Planner`、`Plan` 主流程、扩展、阶段构建与策略快照 |
| estimate.go | `ExpansionEstimate`、`Estimate`、时长粗估、`ShardCIDR`/`DefaultShardSize` |
| planner_test.go | 未知管道、批次、recipe ordinal、执行模式、CIDR 预算与确认、ASN、范围分片 |
| planner_defaults_test.go | 执行默认值补齐、Auth 快照写入 |
| policy_default_test.go | 存储策略默认层低于请求覆盖 |
| stage_override_test.go | 阶段级执行覆盖写入快照 |

## 对外契约（Use this package）

**1. 构造：`New` / `WithClock` / `WithIDs`**

`New(cidrTool capability.CIDRTool) *Planner` 创建 planner。`cidrTool` 可以为 nil：此时 CIDR/范围目标不展开、估算不做地址计数，留给运行时处理。`WithClock` 与 `WithIDs` 仅用于测试确定性，返回同一 planner 以便链式调用。

**2. 物化：`Plan(req Request) (*Plan, error)`**

流程固定为：校验目标非空 → 选择模板（`Request.Template` 优先，否则按 `Request.Pipeline` 查内置模板）→ `pipeline.ValidateTemplate` → `policy.ResolveWithPolicyDefault(preset, PolicyDefault, nil, Override)` → 写入 `ProxyURL`/`Enforcement`/`Auth` → 校验策略中的能力名 → 为缺失能力补齐执行默认值 → `Estimate` → 需要确认且未确认时提前返回 → 展开目标 → 生成 target set、scan 与 stage。

参数语义：
- `Targets` 为空直接返回 `no targets`。
- `ExecutionMode` 为空时默认 `dag`；必须是 `dag` 或 `recipe`，否则报错。
- `TargetSetID` 为空时生成 `ts_<uuid>`；`ScanID` 总是新生成 `scan_<uuid>`。
- `Template` 非空时覆盖 `Pipeline` 字段，但 `Scan.Pipeline` 记录的是模板名。
- `Origin` 为空时记为 `inline`。

返回值：`Plan.Scan`、`Plan.Stages`、`Plan.Targets`、`Plan.TargetSet`、`Plan.Estimate`。当 `RequiresConfirmation=true` 时，只有 `Estimate` 非空，**不会**生成 scan/stage/target 行，调用方确认后应以 `Confirm=true` 重新调用。

**3. 关键字段**

| 字段 | 语义 |
|---|---|
| `Request.Template` | 显式模板，优先于 `Request.Pipeline`；用于 discovery 策略 |
| `Request.Pipeline` | 内置模板名，`Template` 为空时查表 |
| `Request.Preset` | 内置预设名，交给 policy 解析 |
| `Request.PolicyDefault` | 项目存储的策略层，位于 preset 与 override 之间 |
| `Request.Override` | 单次请求覆盖，最高优先级 |
| `Request.ExecutionMode` | `dag`/`recipe`；空值默认 `dag` |
| `Request.Confirm` | 二次确认开关，只影响是否需要返回估算 |
| `Request.BatchID`/`ScheduleID` | 透传到 `Scan`，用于批次与监控历史关联 |
| `Request.TargetSetID` | 为空时由 planner 生成 `ts_<uuid>` |
| `Request.ProxyURL`/`Enforcement`/`Auth` | 平台盖章的出站代理、范围/出网边界与认证材料 |
| `Plan.Scan` | 已填 `Pipeline=tmpl.Name`、`ExecutionMode`、`Policy`、`Spec`、`Status=pending` |
| `Plan.Stages` | 每个模板阶段一个，带 `Ordinal=i+1`、`Deps`、`Inputs`、`Batch`、`Policy` 快照 |
| `Plan.Targets` | 展开后的目标，`Seq` 重排为 1-based，填写 `TargetSetID` 与 `State` |
| `Plan.TargetSet` | `Count` 为展开后数量，`ByType` 按类型计数 |

**4. 典型调用序列**

1. service 解析原始目标得到 `[]*model.Target`，收集项目策略默认与请求覆盖。
2. 调用 `Plan`；若返回 `RequiresConfirmation=true`，把 `Estimate` 的 `Targets`/`Addresses`/`Prefixes`/`Reasons` 展示给用户。
3. 用户确认后带 `Confirm=true` 再次调用，得到完整计划。
4. service 在同一事务中写入 `TargetSet`、`Targets`、`Scan`、`Stages`，随后唤醒 scheduler。
5. scheduler 读取 `Stage.Ordinal`/`Deps`/`Inputs` 开始物化；planner 不再参与运行时。

**5. 估算：`Estimate` 与 `ExpansionEstimate`**

`Estimate(targets, pol, cidrTool)` 统计 `Targets`/`Addresses`/`Prefixes`，对 `cidr` 统计前缀数与分片后的目标数，对 `ip_range` 先转 CIDR 再计数与分片，对 `asn` 仅置 `RequiresASN=true` 并把目标计为 1（真实前缀要等运行时解析）。随后与 `pol.Target.ExpansionBudget` 比较，超限时置 `Exceeds=true` 并在 `Reasons` 中记录具体项。`EstDuration` 只在 `port_scan.PPS` 或 `resolve.QPS` 可用时做粗略除法估算，否则为 0。

`RequiresConfirmation()` 在 `Exceeds` 或 `RequiresASN` 为真时返回 true。注意 `Addresses` 会对 IPv6 `/0` 这类超大值饱和到 `math.MaxInt64`。

**6. 分片：`ShardCIDR`**

`ShardCIDR(cidrTool, cidr, maxAddrs)` 把一个前缀按最多 `maxAddrs` 个地址切分；`maxAddrs <= 0` 时使用 `DefaultShardSize`（65536）。地址数不超过上限时原样返回单元素切片。分片数超过内部 `maxShards`（`1<<20`）返回错误，避免荒谬的 `Split`。

## 状态与生命周期

`Planner` 只持有三项注入依赖：`cidr capability.CIDRTool`、`now func() time.Time`、`newID func() string`，没有存储、缓存、goroutine 或文件句柄。它产出的 `Plan` 是纯数据，由 service 层负责落库；planner 不创建目录、不启动扫描。`Plan` 的生命周期止于调用方接收，未确认的计划可直接丢弃。

由于 `Plan` 不落库，planner 无法检测 `TargetSetID` 是否已被占用、`ScanID` 是否与既有记录冲突。这些唯一性约束由存储层与 service 负责；重复调用 `Plan` 会得到不同的 UUID，不会复用上一次的计划。测试中通过 `WithClock`/`WithIDs` 固定时钟与 ID，使同一请求在相同输入下产生可比较的结构。

## 不变量

1. planner 必须是纯函数式物化：不得 import `internal/storage`，不得发网络请求，不得读时钟以外的环境；时钟与 ID 必须经 `WithClock`/`WithIDs` 注入，否则测试不可复现。
2. 阶段顺序与 `Ordinal` 一一对应：第 i 个模板阶段得到 `Ordinal=i+1`。recipe 模式完全依赖该字段排序；不要用 `CreatedAt` 或 map 顺序替代。
3. `Deps` 由普通输入边推导：排除 `target_set` 伪源、排除 feedback 边、按首次出现去重；feedback 边只写入 `Inputs`，不进入 `Deps`。
4. `Target.Seq` 在物化时重排为 **1-based**（`i+1`）。这是 scheduler 物化游标 `seq > lastSeq`（初值 0）不丢首条记录的前提。
5. 估算先于展开且基于原始目标：确认阈值评估的是“输入规模”，展开后的目标数由 `Plan.Targets` 体现，两者不应混用。
6. 未确认时不得产生任何可持久化实体；只返回估算，避免半成品扫描进入数据库。
7. `ProxyURL` 与 `Enforcement` 在策略解析之后由 planner 盖章，不受用户 override 的 merge 影响；`Auth` 仅在解析结果为空时采用请求级认证。
8. 每个模板阶段恰好生成一个 `Stage`，阶段名与模板名一致且不得重复；新增阶段只能在模板层完成，planner 不做隐式插入。
9. `Plan` 内的 ID 由 `newID` 统一生成；测试替换 ID 生成器时，所有 `scan_`、`stage_`、`tgt_`、`ts_` 前缀仍需保持，下游按前缀识别实体类型。
10. `ShardCIDR` 的 `DefaultShardSize` 只影响单前缀的切分粒度，不改变总地址数；估算与展开必须使用同一分片常量，否则确认阈值与实际任务数会偏离。

## 依赖

- 出：`internal/capability`（`CIDRTool` 接口）、`internal/scanner/model`、`internal/scanner/pipeline`（模板与校验）、`internal/scanner/policy`（解析与快照）、`github.com/google/uuid`。
- 入：`internal/service/scan.go`（构造并调用 `Plan`）、`cmd/xlens/main.go`（用 `mapcidr.New()` 注入 CIDR 工具），以及 scheduler 的测试。
- 红线：非测试代码不得 import `internal/adapter`（CIDR 实现只能通过 `capability.CIDRTool` 接口注入；测试里出现的 `adapter/mapcidr` 不构成生产依赖）；不得 import `internal/storage`、`internal/service`。

## 失败模式与日志

本包不打日志。典型错误：`no targets`、`unknown pipeline %q`、`unknown execution mode %q`、`policy execution references unknown capability %q`、CIDR 计数/分片错误（包装原始值）。`Estimate` 失败会终止计划；未确认的超预算请求**不是错误**，而是返回 `RequiresConfirmation=true`，由 service 决定如何提示用户。

## 测试

- `planner_test.go`：未知管道、`full_recon` 批量域名物化、recipe 模式与 ordinal、非法执行模式、CIDR 服务扫描、超预算后确认、ASN 要求确认、`ip_range` 展开为 CIDR 分片、策略引用未知能力。
- `planner_defaults_test.go`：执行默认值补齐、Auth 写入/不写入阶段快照。
- `policy_default_test.go`、`stage_override_test.go`：策略默认层优先级与阶段级执行覆盖。
- 使用 `mapcidr.New()` 作为 CIDR 工具；不依赖网络或外部二进制。

## 已知限制与技术债

- `Plan` 不填充 `Scan.Name`/`Scan.Targets`（model 注释称它们是只读装饰字段，由查询侧补全）；调用方不要假设这两个字段已就绪。
- `expand` 在 `cidrTool == nil` 时把 CIDR/范围原样透传，此时“展开”并未发生，目标数可能远小于实际扫描量；生产装配必须注入 CIDR 工具。
- `Estimate` 对 ASN 只能标记 `RequiresASN`，无法给出地址规模；两阶段确认因此对 ASN 目标总是触发。
- 模板阶段默认 `Batch` 的回退链是“阶段显式 batch → 能力执行批大小 → `DefaultBatchSize`”，但 `ExecutionOverride.BatchSize` 叠加发生在快照阶段，`batchFor` 读取的是合并后的 `pol.Execution`，两者顺序需保持一致。
- `ExecutionMode` 为空默认 `dag`，而 service 对非 vuln 策略显式选择 `recipe`；直接调用 planner 的代码若忘记传模式，会得到旧 DAG 行为。
- `Estimate` 的 `EstDuration` 是极粗略的线性估计，未考虑并发槽位、重试、feedback 轮次与阶段串行开销；只能用于规模提示，不能作为超时或配额依据。
- `Plan.TargetSet.Count` 使用展开后的数量，但 `Plan.Estimate.Targets` 基于原始目标统计；两者在含 CIDR/范围的请求中天然不同，UI 不应直接相减或比较。
- `applyExecutionOverride` 只在覆盖值大于 0 时生效，无法用阶段 spec 把某个执行字段显式重置为 0（与 policy 的“零值继承”一致）。

## 延伸阅读

- [internal/scanner 层总览](../README.md)
- [internal/scanner/model](../model/README.md)：`Scan`/`Stage`/`Target` 与状态
- [internal/scanner/policy](../policy/README.md)：策略解析与快照
- [internal/scanner/pipeline](../pipeline/README.md)：模板、能力与转换器
- [docs/module-map.md](../../../docs/module-map.md)
