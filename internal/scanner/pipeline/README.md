# internal/scanner/pipeline — 能力注册表、转换器注册表与内置模板

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；仓库总览见 [README.md](../../../README.md)。
> 本包不得 import ProjectDiscovery、storage 或 adapter；它只依赖 model 与 core/asset。

## Summary

本包定义扫描能力（capability）的强类型输入/输出契约，维护从上游记录类型到下游输入类型的显式转换器注册表，内置 12 个管道模板。它是 Contract / Converter / Reducer 三个类型化接缝中的前两个：Reducer 注册表在 [internal/scanner/reduce](../reduce/README.md)，本包只通过 `Contract.Assets` 声明能力会产出哪些资产类型。最重要的入口是 `Capability`、`ConverterByName`、`TemplateByName` 与 `ValidateTemplate`（用户自定义 spec 编译器已随自定义 pipeline 一并移除；旧多阶段模板 full_recon/discovery/web_discovery/api_discovery/api_discovery_full 已删除，多阶段链路由 internal/recon 的固定 Recipe 编译）。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| contract.go | 能力名常量、`InputKind`、`Contract`/`CapabilityInfo` 与 `capabilities` 注册表 |
| converter.go | `Converter` 类型、28 个转换器注册与实现、`SchemesForPort` |
| templates.go | `TargetSetSource`、`InputEdge`/`StageTemplate`/`Template`、内置模板、`ValidateTemplate` |
| options.go | 每能力可覆盖选项白名单 `capabilityOptions`、`ValidateOptions`、`ConvertersFor`、候选建议 |
| *_test.go | 模板校验、转换器与选项白名单测试 |

## 对外契约（Use this package）

**1. 能力注册表**

`Capability(name) (CapabilityInfo, bool)` 返回能力的信息：`Contract.Input`、`Contract.Output`（空字符串表示终端消费者，不产出阶段记录）、`Contract.Assets`，以及 `Phase`（1 可执行，2 保留）。`CapabilityNames()` 列出全部名字。当前 Phase 1 能力共 18 个：`subdomain`、`resolve`、`generate`、`asn_resolve`、`port_scan`、`http_probe`、`tls_inspect`、`crawl`、`runtime_crawl`、`api_extract`、`vuln_scan`、`service_fingerprint`、`fuzz`、`brute`、`takeover`、`url_history`、`sensitive_scan`、`page_fetch`；`subdomain_bruteforce` 为 Phase 2 保留，编译时会被拒绝。

**2. 转换器注册表**

`ConverterByName(name)` / `ConverterNames()` / `ConvertersFor(from, to)` 查询显式边转换器。`Converter.Fn` 接收/返回 `[]json.RawMessage`，必须是纯函数；`From`/`To` 必须与源阶段输出、目标能力输入完全匹配。`SchemesForPort(port, tls)` 给出端口对应的 HTTP 方案（443/8443/9443 或 TLS 为 https，80/8080/8000/8888/3000 为 http，其余两者都试），供转换器构造探测 URL。注意 `api_records_to_probe_targets`：api_extract 阶段的合同输出 kind 是 `domain_records`，但其 sink 物理上混合输出 EndpointRecord / JSDocumentResult / DomainRecord；该转换器只把能识别为 EndpointRecord（method+url 且无 `host`/`body_hash`）的记录转成 HTTP(S) ProbeTarget（空值/非法/带 userinfo 的 URL 跳过，稳定去重），JS 文档与挖掘域名分别由 `domain_records_to_resolve_names` 等各自的转换器消费。

**3. 模板与校验**

`TemplateByName(name)` 返回内置模板（`dns`、`subdomain_enum`、`http_probe`、`tls_inspect`、`crawl`、`runtime_crawl`、`port_scan`、`service_scan`、`weak_password`、`vulnerability_scan`、`fuzz`、`api_extract`、`page_watch`；产品入口由 [internal/service/rules](../../service/rules/README.md) 的 productPipelines 目录决定，page_watch 仅由页面监控 runner 内部创建）。`TemplateNames()` 列出名字。`ValidateTemplate(t)` 检查重名、未知能力、空输入、边来源顺序（只能引用 `target_set` 或已声明阶段）与转换器方向；不再存在 feedback 边或 feedback 策略。`service_scan` 与 `weak_password` 里的 `brute` 阶段是 Optional：执行器未接线时调度器自动跳过，接线后仍由策略 `capability.bruteforce.enabled` 与非空弱口令字典双门把关。

**4. 选项白名单校验**

`ValidateOptions(capability, opts)` 对照各能力的选项白名单校验键与值类型：未知键返回 `unknown_option` 诊断并附候选名，类型不符返回 `option_type`。诊断是结构化 `Diagnostic`（保留于此，供人工与 Agent 一次修正多处）。白名单刻意排除代理/范围/解析器与服务器本地文件路径（ADR 0004/0010：PD 参数不外泄）。

## 状态与生命周期

本包无运行期状态。`capabilities`、`converters`、`templates`、`capabilityOptions` 都是包级只读注册表，`Converter` 在 `init()` 中注册。模板按值返回（`Template` 内含切片，调用方不应修改后假定全局生效）。无 goroutine、定时器或文件句柄。

## 不变量

1. 能力的 `Output == ""` 表示终端消费者（`vuln_scan`、`fuzz`、`brute`、`takeover`、`sensitive_scan`、`page_fetch`），此类阶段不能作为普通边的上游；`sourceKind` 会拒绝。`service_fingerprint` 产出 `service_records`（服务识别记录），由 `service_records_to_brute_targets` 喂给可选的 brute 阶段。
2. 阶段输入类型必须由**显式转换器**连接，或源/目标 kind 完全相等（identity）。不允许隐式类型转换。
3. 每条输入边只能引用 `target_set` 伪源或模板中已声明的上游阶段；不存在 feedback 边，边在物化时经游标增量消费且仅消费一次。
4. 转换器必须保持纯函数语义，不得触网、读文件或修改入参切片元素；它们被 scheduler 物化与测试直接调用。
5. 只有 `Phase == 1` 的能力可执行；`ValidateTemplate` 对未注册或 Phase 2 能力返回错误。
6. 选项白名单刻意排除代理、作用域、resolver 等能扩大扫描边界或读取服务端文件的字段；新增选项必须评估是否泄漏 PD 参数。

## 依赖

- 出：`internal/core/asset`（`Contract.Assets` 的资产类型）、`internal/scanner/model`（转换器解码/编码强类型记录）。
- 入：`internal/scanner/planner`（取模板并校验）、`internal/scanner/scheduler`（recipe 使用模板）、`internal/service/rules`（产品 pipeline 目录）、`internal/discovery`、`internal/recon`（固定 recipe 引用模板/能力）。
- 红线：不得 import `internal/adapter`、`internal/storage`；不得依赖 ProjectDiscovery。

## 失败模式与日志

本包不打日志。`ValidateTemplate` 返回带模板名/阶段名的错误；`ValidateOptions` 返回诊断列表而不是在第一个错误处停止，便于人和 Agent 一次修正多个问题。未知能力、未知选项、转换器方向不匹配都会附带候选名。

## 测试

- `pipeline_test.go`：内置模板全部通过校验、非法边被拒、Phase 2 能力仍注册、转换器行为（端口/TLS/URL 构造）。
- `converter_test.go` / `converter_portname_test.go` / `converter_dast_test.go` / `converter_api_test.go`：SAN 通配符处理、IPv4/名称偏好、crawl 到 vuln 的去重、api 混合输出桶的 Endpoint 甄别与安全 URL 过滤。
- 全部为纯内存测试，无网络或外部二进制依赖。

## 已知限制与技术债

- `TargetSetSource` 是字符串伪阶段名，模板与 planner 各自识别；新增伪源需要同步两处。
- `ValidateTemplate` 校验边；选项白名单校验独立为 `ValidateOptions`，历史 spec 编译器删除后诊断结构 `Diagnostic` 保留给选项校验。
- `CapabilityNames()`/`TemplateNames()` 返回顺序不稳定（map 遍历），调用方若需要确定性输出应自行排序。

## 延伸阅读

- [internal/scanner 层总览](../README.md)
- [internal/scanner/planner](../planner/README.md)：模板 → 固定阶段链与扫描计划
- [internal/scanner/reduce](../reduce/README.md)：第三个类型化接缝 Reducer
- [docs/module-map.md](../../../docs/module-map.md)
