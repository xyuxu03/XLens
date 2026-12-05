# internal/recon — 固定、有界的侦察 recipe

> 分层与依赖红线见 [docs/module-map.md](../../docs/module-map.md)；仓库总览见 [README.md](../../README.md)。
> 本包只生成线性的 `pipeline.Template`，不执行扫描、不访问存储、不暴露 DAG 或反馈环。

## Summary

`internal/recon` 把产品内置的六种发现策略编译成固定、线性的阶段模板：`subdomain`、`web`、`network`、`full`、`tls`、`vuln`。每个 recipe 的阶段名、能力、输入边都是硬编码常量，阶段只依赖更早阶段或目标集，不携带反馈策略，因而不会出现用户自定义的任意 DAG 或无限循环。证书 SAN 扩展被显式建模为 `san_resolve`/`san_port`/`san_http` 阶段，最多执行一次。

本包**不负责**目标解析、策略合并或执行调度；它只产出经 `pipeline.ValidateTemplate` 校验的模板，由 service 交给 planner/scheduler。对外入口是 `Template(strategy, noBrute)`（`vuln` 委托给 `VulnTemplate`）。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| recipe.go | 策略常量、阶段/输入边构造辅助、`Template`/`VulnTemplate` 与 `withoutBrute`。 |
| recipe_test.go | 校验各 recipe 的线性性、SAN 单次展开、`noBrute` 行为与未知策略报错。 |

## 对外契约（Use this package）

- `Template(strategy string, noBrute bool) (pipeline.Template, error)`：
  - `strategy` 必须是 `StrategySubdomain`、`StrategyWeb`、`StrategyNetwork`、`StrategyFull`、`StrategyTLS`、`StrategyVuln`（值为 `subdomain`/`web`/`network`/`full`/`tls`/`vuln`）；其他值返回 `no fixed recipe for strategy "<x>"`。
  - `vuln` 等价于 `VulnTemplate(noBrute, false)`。
  - `noBrute=true` 时删除 `brute` 阶段，并从所有阶段输入中移除 `From == "brute"` 的边；根目标边保留。
  - 返回前调用 `pipeline.ValidateTemplate`，失败会包上 `validate <strategy> recipe: ...`。
- 阶段形状（按顺序）：
  - `full`（21 阶段）：`subdomain → brute → resolve → archive? → port → fingerprint → http → tls → san_resolve → san_port → san_http → takeover? → crawl? → runtime? → api → api_resolve? → api_http? → sensitive? → vuln? → fuzz? → asn?`；
  - `web`（14）：`subdomain → brute → resolve → archive? → http → tls → san_resolve → san_http → takeover? → crawl? → api → api_resolve? → api_http? → sensitive?`；
  - `network`（8）：`resolve → port → fingerprint → http → tls → san_resolve → san_port → san_http`；
  - `subdomain`（6）：`subdomain → brute → resolve → tls → san_resolve → takeover?`；
  - `tls`（4）：`resolve → tls → san_resolve → takeover?`；
  - `vuln`（10；`dast=true` 时 15）：`subdomain → brute → resolve → archive? → http → tls → san_resolve → san_http → takeover? → crawl?(dast) → api(dast) → api_resolve?(dast) → api_http?(dast) → sensitive?(dast) → vuln`。
  - 带 `?` 的阶段 `Optional=true`，其余为必需阶段。
- `VulnTemplate(noBrute, dast bool)`：`dast=true` 追加可选 `crawl` 阶段、必需 `api` 阶段与有界的 api 反馈链（`api_resolve`/`api_http`），并把 `crawl_records_to_vuln_targets` 边并入 `vuln` 输入；nuclei 的 tags/severities 由 service 层经 policy override 注入，不由本包管理。
- `full` 的可选 `runtime` 阶段在 `crawl` 后执行一次浏览器运行时采集，并作为额外 `crawl_records` 输入 `api`。它继续走同一 `api_extract → reducer → merger`，默认零模型调用；`OnFailure=continue` 保证 Chrome 缺失或运行时失败时仍执行原有静态 API 提取。
- api 反馈链（web/full/dast-vuln）：`api` 之后的 `api_resolve`（`domain_records_to_resolve_names`，JS 挖掘域名解析一次）与 `api_http`（`api_records_to_probe_targets` 从混合 api 输出中只取 Endpoint 候选做活性探测 + `resolve_records_to_probe_targets` 探测已解析的 JS 域名）。两者都是 `Optional` 的单次扩展阶段，没有指回早期阶段的反馈边；sensitive/vuln/fuzz 的输入不消费这条链。
- 能力对应：`pipeline.CapSubdomain`、`CapGenerate`、`CapResolve`、`CapPortScan`、`CapServiceFP`、`CapHTTPProbe`、`CapTLSInspect`、`CapCrawl`、`CapAPIExtract`、`CapVulnScan`、`CapFuzz`、`CapASNResolve`；根输入来自 `pipeline.TargetSetSource`。
- 输入边通过 `pipeline.InputEdge{From, Convert}` 表达；转换名如 `targets_to_resolve_names`、`subdomain_records_to_resolve_names`、`resolve_records_to_port_targets`、`targets_to_probe_targets`、`probe_records_to_vuln_targets`、`tls_records_to_resolve_names` 等必须与 `internal/scanner/pipeline` 注册的转换器一致，否则校验失败。

## 状态与生命周期

本包无状态：所有 recipe 在每次调用时重新构造，不缓存、不持有 goroutine、定时器或文件。返回的 `pipeline.Template` 由调用方拥有。

## 不变量

1. recipe 必须保持线性：任何阶段的输入只能来自目标集或更早阶段；破坏后 scheduler 会重新引入无界反馈。
2. SAN 扩展只能通过显式的 `san_*` 阶段发生一次（`vuln` 同样遵守）；不要在 `resolve` 或 `tls` 上加回反馈边。
3. 删除 `brute` 时必须同时删除消费者边，否则模板校验会因引用不存在阶段而失败。
4. 阶段名在同一 recipe 内唯一（`scan_stage` 的 `UNIQUE(scan_id, name)` 依赖这一点）。
5. 修改能力/转换名必须与 `internal/scanner/pipeline` 的注册表同步，不能只改本包。

## 依赖

- 出：`internal/scanner/pipeline`（`Template`、`StageTemplate`、`InputEdge`、能力常量、`ValidateTemplate`）。
- 入：`internal/discovery` 的 `Template` 对所有策略调用本包；`internal/service` 间接消费生成结果。
- 红线：本包不依赖 storage/adapter；符合分层。

## 失败模式与日志

本包不写日志。失败只有三种：未知策略、模板校验失败、`noBrute` 后仍存在非法边。错误会带策略名，便于定位是 recipe 定义还是 pipeline 注册表变更。无 scan event、无重试。

## 测试

- `recipe_test.go`：断言各 recipe 的阶段数、输入边只指向更早阶段、每个 recipe 恰好一个 `san_resolve`；`noBrute` 删除 producer 与消费者边；未知策略明确报错；`vuln` recipe 的线性性与 `dast` 行为。
- 未覆盖：每个转换名与 pipeline 注册表的端到端对照（由 `discovery_test.go` 的模板校验间接覆盖）。

## 已知限制与技术债

- recipe 是硬编码的，新增策略或调整阶段必须改代码并同步测试；这是有意的产品约束，不是遗漏。
- `full` 的 `asn` 阶段只消费 `resolve`，不消费新解析出的 SAN 域名，语义上可能少覆盖一轮 ASN 扩展。
- SAN 只扩展一次（曾由反馈环多轮扩展）；这是有界性的有意取舍。
- api 反馈链同样只扩展一次：`api_resolve`/`api_http` 只消费 `api` 一次物化的输出，解析出的 JS 域名不会再次进入 extract/crawl。

## 延伸阅读

- [internal/discovery](../discovery/README.md)：策略目录与 `vuln` 策略的参数注入。
- [docs/module-map.md](../../docs/module-map.md)：策略目录与 recipe 的分层位置。
- [README.md](../../README.md)：仓库总览。
