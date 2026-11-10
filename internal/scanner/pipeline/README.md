# internal/scanner/pipeline — 能力注册表、转换器注册表与内置模板

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；仓库总览见 [README.md](../../../README.md)。
> 本包不得 import ProjectDiscovery、storage 或 adapter；它只依赖 model 与 core/asset。

## Summary

本包定义扫描能力（capability）的强类型输入/输出契约，维护从上游记录类型到下游输入类型的显式转换器注册表，内置 14 个管道模板，并提供用户自定义管道 spec 的严格解码与编译（ADR 0010）。它是 Contract / Converter / Reducer 三个类型化接缝中的前两个：Reducer 注册表在 [internal/scanner/reduce](../reduce/README.md)，本包只通过 `Contract.Assets` 声明能力会产出哪些资产类型。最重要的入口是 `Capability`、`ConverterByName`、`TemplateByName`、`ValidateTemplate` 与 `Compile`。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| contract.go | 能力名常量、`InputKind`、`Contract`/`CapabilityInfo` 与 `capabilities` 注册表 |
| converter.go | `Converter` 类型、23 个转换器注册与实现、`SchemesForPort` |
| templates.go | `TargetSetSource`、`InputEdge`/`StageTemplate`/`Template`、内置模板、`ValidateTemplate` |
| spec.go | 用户管道 `Spec`/`StageSpec`/`Parameter`、严格 JSON/YAML 解码、`Compile` 与诊断 |
| options.go | 每能力可覆盖选项白名单 `capabilityOptions`、`ValidateOptions`、`ConvertersFor`、候选建议 |
| *_test.go | 模板校验、转换器、spec 编译与选项白名单测试 |

## 对外契约（Use this package）

**1. 能力注册表**

`Capability(name) (CapabilityInfo, bool)` 返回能力的信息：`Contract.Input`、`Contract.Output`（空字符串表示终端消费者，不产出阶段记录）、`Contract.Assets`，以及 `Phase`（1 可执行，2 保留）。`CapabilityNames()` 列出全部名字。当前 Phase 1 能力共 13 个：`subdomain`、`resolve`、`generate`、`port_scan`、`http_probe`、`tls_inspect`、`crawl`、`vuln_scan`、`asn_resolve`、`cidr_expand`、`api_extract`、`service_fingerprint`、`fuzz`；`subdomain_bruteforce` 为 Phase 2 保留，编译时会被拒绝。

**2. 转换器注册表**

`ConverterByName(name)` / `ConverterNames()` / `ConvertersFor(from, to)` 查询显式边转换器。`Converter.Fn` 接收/返回 `[]json.RawMessage`，必须是纯函数；`From`/`To` 必须与源阶段输出、目标能力输入完全匹配。`SchemesForPort(port, tls)` 给出端口对应的 HTTP 方案（443/8443/9443 或 TLS 为 https，80/8080/8000/8888/3000 为 http，其余两者都试），供转换器构造探测 URL。

**3. 模板与校验**

`TemplateByName(name)` 返回内置模板（`dns`、`subdomain_enum`、`http_probe`、`tls_inspect`、`crawl`、`port_scan`、`service_scan`、`discovery`、`web_discovery`、`api_discovery`、`full_recon`、`api_discovery_full`、`vulnerability_scan`、`fuzz`）。`TemplateNames()` 列出名字。`ValidateTemplate(t)` 检查重名、未知能力、空输入、边来源顺序、转换器方向、feedback 边与 feedback 策略配对；feedback 边允许引用模板中靠后的阶段（如 TLS SAN 回流到 resolve），普通边必须引用已出现阶段或 `target_set`。

**4. Spec 编译**

`DecodeSpecJSON` / `DecodeSpecYAML` 严格解码（未知字段报错）；`Compile(spec) CompileResult` 校验 schema 版本、名称、参数类型/范围、能力与选项白名单、边类型，并在唯一转换器时自动推断 `Convert`（`targets→probe_targets` 的特殊歧义保持历史上的 `targets_to_probe_targets`）。诊断是结构化 `Diagnostic`，未知名称带候选建议。`CompileResult.OK()` 判断是否无 error 级诊断。

## 状态与生命周期

本包无运行期状态。`capabilities`、`converters`、`templates`、`capabilityOptions` 都是包级只读注册表，`Converter` 在 `init()` 中注册。模板按值返回（`Template` 内含切片，调用方不应修改后假定全局生效）。无 goroutine、定时器或文件句柄。

## 不变量

1. 能力的 `Output == ""` 表示终端消费者（`vuln_scan`、`service_fingerprint`、`fuzz`），此类阶段不能作为普通边的上游；`sourceKind` 会拒绝。
2. 阶段输入类型必须由**显式转换器**连接，或源/目标 kind 完全相等（identity）。不允许隐式类型转换。
3. Feedback 边不进入 `Deps`，不阻塞首次物化；启用 feedback 策略却没有 feedback 边、或有 feedback 边却没有启用策略，都是模板错误。
4. 转换器必须保持纯函数语义，不得触网、读文件或修改入参切片元素；它们被 scheduler 物化与测试直接调用。
5. 只有 `Phase == 1` 的能力可执行；`Compile` 会拒绝 Phase 2 能力，`ValidateTemplate` 对未注册能力返回错误。
6. 选项白名单刻意排除代理、作用域、resolver 等能扩大扫描边界或读取服务端文件的字段；新增选项必须评估是否泄漏 PD 参数。

## 依赖

- 出：`internal/core/asset`（`Contract.Assets` 的资产类型）、`internal/scanner/model`（转换器解码/编码强类型记录）。
- 入：`internal/scanner/planner`（取模板并校验）、`internal/scanner/scheduler`（追加阶段时校验能力、recipe 使用模板）、`internal/service`（自定义管道 CRUD 与编译）、`internal/discovery`、`internal/recon`（固定 recipe 引用模板/能力）。
- 红线：不得 import `internal/adapter`、`internal/storage`；不得依赖 ProjectDiscovery。

## 失败模式与日志

本包不打日志。`ValidateTemplate` 返回带模板名/阶段名的错误；`Compile` 返回诊断列表而不是在第一个错误处停止，便于人和 Agent 一次修正多个问题。未知能力、未知选项、转换器方向不匹配都会附带候选名。`DecodeSpec*` 的严格模式会把拼写错误直接暴露为解码错误。

## 测试

- `pipeline_test.go`：内置模板全部通过校验、非法边被拒、Phase 2 能力仍注册、转换器行为（端口/TLS/URL 构造）。
- `converter_test.go` / `converter_portname_test.go` / `converter_dast_test.go`：SAN 通配符处理、IPv4/名称偏好、crawl 到 vuln 的去重。
- `spec_test.go`：合法 spec 的自动推断、未知能力/选项候选、选项类型、特权选项拒绝、参数替换与范围、schema 版本、YAML 严格解码。
- 全部为纯内存测试，无网络或外部二进制依赖。

## 已知限制与技术债

- `TargetSetSource` 是字符串伪阶段名，模板与 planner 各自识别；新增伪源需要同步两处。
- `Compile` 的转换器自动推断对 `targets→probe_targets` 有特例，历史兼容逻辑分散在编译器中，新增同类歧义时容易遗漏。
- `ValidateTemplate` 与 `Compile` 都做边校验，但诊断丰富度不同；自定义 spec 走 `Compile`，内置模板走 `ValidateTemplate`，两套逻辑需要保持同步。
- `CapabilityNames()`/`TemplateNames()` 返回顺序不稳定（map 遍历），调用方若需要确定性输出应自行排序。

## 延伸阅读

- [internal/scanner 层总览](../README.md)
- [internal/scanner/planner](../planner/README.md)：模板 → 阶段 DAG
- [internal/scanner/reduce](../reduce/README.md)：第三个类型化接缝 Reducer
- [docs/module-map.md](../../../docs/module-map.md)
