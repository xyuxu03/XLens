# internal/discovery — 面向用户的策略目录

> 分层与依赖红线见 [docs/module-map.md](../../docs/module-map.md)；仓库总览见 [README.md](../../README.md)。
> 本包只负责“策略名 → 模板/参数”的目录与编译；不执行扫描、不访问存储、不暴露 Pipeline/Stage/Converter 类型给用户。

## Summary

`internal/discovery` 是对外暴露的发现策略目录。用户只选择策略名与 `Params`（是否爆破、漏洞 tag/severity、DAST 等），包内把策略编译成 `internal/recon` 的固定线性 recipe：`subdomain`、`web`、`network`、`full`、`tls`、`vuln` 全部委托给 `recon.Template`/`recon.VulnTemplate`。旧的 `vuln` 反馈 DAG 构建器已删除。目录还提供 `List`、`ByName`、`StrategyNames`、`IsStrategy`，以及内置子域爆破字典（`default_words.go` + 嵌入的 `words.txt`）。

本包**不负责**执行模板或合并策略；service 在 `ScanService` 中调用 `Template` 后，所有扫描统一标记为 `model.ExecutionRecipe`。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| discovery.go | 策略目录、`Params`、默认漏洞 tag/severity、`ByName`/`List`/`Template`。 |
| default_words.go | 嵌入并解析子域爆破字典；`DefaultBruteWords`/`LoadBruteWords`。 |
| words.txt | 内置约 1.97 万条子域爆破词表（来自公开 ARL/domain_2w 字典）。 |
| discovery_test.go | 全部策略校验、`web` 不扫端口、无反馈、SAN 单次展开等。 |
| dast_test.go | DAST 追加 crawl 与 vuln 输入的形状。 |

## 对外契约（Use this package）

- `Template(name string, p Params) (pipeline.Template, error)`：
  - 全部策略（含 `vuln`）调用 `internal/recon` 的固定 recipe；`no_brute` 删除 `brute` 阶段及消费者边。
  - `vuln` 走 `recon.VulnTemplate(p.NoBrute, p.Dast)`：`subdomain → brute → resolve → http → tls → san_resolve → san_http → crawl?(dast) → vuln`；`Dast=true` 时在探测后插入可选 `crawl`，并让 `vuln` 消费 `crawl_records_to_vuln_targets`。
  - 未知策略返回 `unknown discovery strategy "<x>"`；最终模板都经过 `pipeline.ValidateTemplate`。
- `Params` 字段与 JSON 键：`Tags`(`tags`)、`Severities`(`severities`)、`NoBrute`(`no_brute`)、`Dast`(`dast`)。`Tags`/`Severities`/`Dast` 仅 `vuln`（及 `full` 的 vuln 阶段策略注入）有效；`NoBrute` 对含爆破的策略生效。旧的 `max_rounds`/`max_jobs_per_stage` 已随反馈执行器一并删除，请求里再出现会因 strict decode 被拒绝。
- `DefaultVulnTags`：`cve`、`unauth`、`exposure`、`misconfig`、`default-login`、`takeover`；`DefaultVulnSeverities`：`low`、`medium`、`high`、`critical`。两者为空切片时分别表示不过滤。
- `ByName(name) (Strategy, bool)`：返回目录描述符（含 `Name`/`Title`/`Description`/`Defaults`）。
- `List() []Strategy`：返回按 `Name` 排序的描述符副本；`StrategyNames()` 返回 map 遍历顺序的名字（不保证排序）；`IsStrategy(name)` 判断是否为内置策略。
- `DefaultBruteWords() []string`：返回嵌入字典副本；`LoadBruteWords(path)`：`path` 为空或文件无有效词时回退内置字典，读取失败返回错误。

## 状态与生命周期

包级只有首次使用时解析一次的 `defaultWords`（只读切片）与 `strategies` 目录 map；没有 goroutine、定时器或文件句柄。所有 `Template` 调用返回新构造的模板，调用方可自由修改。

## 不变量

1. 所有发现策略必须走 `internal/recon` 的固定 recipe，不得在 `discovery` 中重新引入反馈边或 build 函数；否则会破坏“固定、有界”的产品承诺。
2. `web`/`vuln` 策略不得出现 `pipeline.CapPortScan`；它们通过常见 Web 端口直探，而不是端口扫描。
3. SAN 扩展在固定 recipe 中只能由 `san_*` 阶段发生一次；`vuln` 也不再有任何反馈轮次。
4. `DefaultVulnTags` 必须包含 `cve`（测试显式断言），否则 CVE 模板会被静默跳过。

## 依赖

- 出：`internal/recon`（固定 recipe）、`internal/scanner/pipeline`（模板/能力/校验）。
- 入：`internal/service/scan.go` 与调度/批量 orchestration 调用 `Template`/`IsStrategy`/`DefaultVulnTags`/`DefaultVulnSeverities`。
- 红线：本包不依赖 storage/adapter；符合分层。

## 失败模式与日志

本包不写日志。失败以 error 返回：未知策略、模板校验失败、字典文件读取失败。错误文本包含策略名，便于定位；无 scan event、无重试。`LoadBruteWords` 读到空文件时静默回退内置字典，调用方无法区分“空自定义文件”和“成功加载”。

## 测试

- `discovery_test.go`：所有策略默认参数可校验；`web` 无端口扫描；固定策略无反馈边；SAN 只展开一次（含 `vuln`）；未知策略报错；`vuln` 形状包含 `CapVulnScan` 且默认 tag/severity 非空。
- `dast_test.go`：DAST 时 crawl 与 vuln 输入边数量/形状。
- 未覆盖：`List` 排序、`LoadBruteWords` 的自定义文件与空文件回退。

## 已知限制与技术债

- `StrategyNames` 顺序不稳定；若用于展示需自行排序。
- 内置字典与自定义字典都不做去重之外的校验（大小写已归一）。
- `SAN 扩展只有一轮（曾由反馈环多轮扩展）；这是有界性的有意取舍，由此漏掉的深层域名需要再次发起扫描或手工补充目标。

## 延伸阅读

- [internal/recon](../recon/README.md)：六种固定线性 recipe（含 `vuln`）。
- [docs/module-map.md](../../docs/module-map.md)：策略目录到 recipe 的分层位置。
- [README.md](../../README.md)：仓库总览。
