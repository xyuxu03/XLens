# internal/scanner/policy — 四维扫描策略、预设与解析顺序

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；仓库总览见 [README.md](../../../README.md)。
> 本包只表达 XLens 语义，不映射 ProjectDiscovery CLI 参数，也不 import `internal/pipeline` 或 `internal/adapter`。

## Summary

本包定义 `ScanPolicy` 四维模型（Execution / Capability / Target / Pipeline，另含 Auth、Proxy 与平台强制边界），内置 `stealth`、`normal`、`aggressive`、`custom` 四个预设，并按“内置预设 → 存储的策略默认 → 管道默认 → 请求覆盖”的字段级优先级合并出最终策略。它还提供认证材料渲染、端口预设解析、快照序列化与结构校验。本包**不负责**判断能力名是否存在于 pipeline 注册表（由 planner 完成，以避免 policy→pipeline 依赖），也不负责真正的限速或执行。最重要的入口是 `ResolveWithPolicyDefault`、`Preset`、`Validate` 与 `ScanPolicy.Snapshot`。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| policy.go | `ScanPolicy` 及各维选项类型、`AuthOptions`、`Enforcement`/`EgressRules`、`Validate`、`Snapshot`/`CapabilitySnapshot`、`UnmarshalStrict` |
| presets.go | 四个内置预设、`Preset`/`PresetNames`、`DefaultExecution` |
| resolve.go | `Resolve`/`ResolveWithPolicyDefault` 与字段级 `merge*` 函数 |
| ports.go | `CommonPorts`、端口预设常量、`ResolvePortPreset`、`CommonPortsString` |
| policy_test.go / presets_test.go / resolve_default_test.go / auth_test.go / ports_test.go | 合并优先级、快照往返、认证头、端口解析测试 |

## 对外契约（Use this package）

**1. 解析策略：`ResolveWithPolicyDefault`**

`ResolveWithPolicyDefault(preset string, policyDefault, pipelineDefault, override *ScanPolicy) (*ScanPolicy, error)` 先取内置预设，再依次叠加存储的策略默认、管道默认与请求覆盖，最后校验并返回。`Resolve(preset, pipelineDefault, override)` 是省略存储默认层的兼容入口。未知预设返回 `unknown preset %q`；校验失败返回具体字段错误。合并是**字段级**的：高优先级层中的零值（`0`、`""`、`nil`、空切片）表示“继承”，不会覆盖低层。返回的策略是独立副本，调用方可安全修改。

**2. 获取预设：`Preset` / `PresetNames` / `DefaultExecution`**

`Preset(name)` 返回预设副本（深拷贝 `Execution` map），`custom` 预设的 `Execution` 为空，依赖 planner 的 `fillExecutionDefaults` 为每个能力补齐默认值。`DefaultExecution()` 返回 `Concurrency=10`、`Timeout=5m`、`Retry=1`、`BatchSize=100` 的兜底执行策略。

**3. 认证与快照**

`AuthOptions.Empty()` 判断是否无认证材料；`HeaderPairs()` 把 headers 按 key 排序渲染为 `Key: Value`，Cookie 固定在最后，便于确定性快照。`ScanPolicy.Snapshot()` 序列化完整策略；`CapabilitySnapshot(capability)` 只序列化某个能力的选项（`subdomain`→`Capability.Subdomain`、`resolve`→`Capability.DNS`、`port_scan`→`Capability.Port` 等），未知能力返回 `nil, nil`。

**4. 端口预设**

`ResolvePortPreset(preset, ports, topPorts)` 的优先级是显式 `ports` → 显式 `topPorts` → 预设默认。`top-1000` 与 `full` 返回 naabu 简写；`common` 与 `custom`（未显式指定时）返回精选的 `CommonPorts`（约 75 个常见暴露端口），保证扫描不会空跑。

**5. 严格解码与校验**

`UnmarshalStrict` 拒绝未知字段，避免 `"http"` 这类拼写错误被静默吞掉。`Validate` 检查 `scope_enforcement`、`pause_mode`、负的 `max_targets`、扩展预算、每个能力的并发/QPS/PPS/超时/重试/批大小是否为负；不检查能力名是否注册。

## 状态与生命周期

本包无运行期状态。`presets` 是包级只读映射，`Preset` 返回副本；`CommonPorts` 是导出变量、`commonPortsString` 在包初始化时计算一次。解析结果由 planner 写入 `Scan.Policy` 与 stage/job 的快照，生命周期随扫描记录，不由本包管理。

## 不变量

1. 合并优先级固定为 preset → policy default → pipeline default → request override；零值表示继承。改变顺序会让项目级策略或单次请求覆盖失效。
2. `Auth` 是整体替换：覆盖层的 `Auth` 非空即替换整份认证材料，不做逐字段合并；空的覆盖层不会清空下层认证。
3. `ProxyURL` 与 `Enforcement` **不参与 merge**。它们由 planner 在解析后显式写入（代理来自项目 egress 选择，Enforcement 由服务端盖章），用户覆盖不能借此扩大出网边界。
4. `custom` 预设的 `Execution` 为空是预期行为，执行默认值必须由 planner 补齐，否则 job 会没有超时和批大小。
5. `Validate` 必须保持无副作用且不依赖 pipeline 注册表；新增能力名校验应放在 planner，而非这里。
6. 预设返回副本；直接返回映射值会让调用方修改全局预设。

## 依赖

- 出：仅标准库（`encoding/json`、`time`、`sort` 等），刻意保持零内部依赖，使策略可在无扫描引擎的进程中解析。
- 入：`internal/scanner/planner`（解析并快照）、`internal/service`（策略 CRUD、请求覆盖、运行时配置）、`internal/scanner/exec`（读取执行字段、Guard 检查认证/代理）、`internal/api/rules.go`（预设与端口展示）、`cmd/xlens`。
- 红线：不得 import `internal/scanner/pipeline`（会造成 policy↔pipeline 循环，能力名校验因此在 planner）；不得依赖 ProjectDiscovery。

## 失败模式与日志

本包不打日志。失败返回错误：未知预设、非法 `scope_enforcement`/`pause_mode`、负值、覆盖层的未知 JSON 字段。`ResolveWithPolicyDefault` 在校验失败时直接返回错误，不产出部分策略。排查时看错误文本中的字段路径（如 `execution.http_probe.qps`、`override: unknown field`）。

## 测试

- `policy_test.go`：预设副本、合并优先级、`custom` 空基线、未知预设、校验、快照往返。
- `presets_test.go`：预设能力默认值、`UnmarshalStrict` 拒绝未知字段。
- `resolve_default_test.go`：存储策略默认层位于 preset 与 request override 之间。
- `auth_test.go`：`HeaderPairs` 排序与 Cookie 追加、`merge` 传递 Auth。
- `ports_test.go`：端口预设优先级、`CommonPorts` 非空且含 22、去重。
- 全部为纯内存测试，无网络依赖。

## 已知限制与技术债

- `CommonPorts` 是导出的可变切片，调用方误改会影响 `commonPortsString`（后者已固化，但 `CommonPorts` 本身仍可被改）。建议改为返回副本的访问器。
- “零值 = 继承”意味着无法用覆盖层把 `max_targets` 显式重置为 0（`aggressive` 用 0 表示不限制，但在合并中 0 又表示继承），语义有歧义。
- `merge` 只处理 Execution/Capability/Target/Pipeline/Auth/Name，`HTTP.Headers` 等 map 是整体替换而非合并；需要部分覆盖时只能提供完整 map。
- `CapabilitySnapshot` 的 switch 使用硬编码能力名，新增能力若忘记登记会得到 `nil` 快照，建议与 pipeline 的 Contract 保持同步检查。

## 延伸阅读

- [internal/scanner 层总览](../README.md)
- [internal/scanner/planner](../planner/README.md)：策略解析与快照物化
- [internal/scanner/pipeline](../pipeline/README.md)：能力名与 `Contract`
- [docs/module-map.md](../../../docs/module-map.md)
