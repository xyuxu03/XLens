# internal/scanner/target — 目标解析、分类、规范化与去重

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；仓库总览见 [README.md](../../../README.md)。
> 本包是纯逻辑：不发起网络请求、不读写文件（`ParseFile` 只读调用方传入的 reader），也不做 CIDR/ASN 展开。

## Summary

本包把用户提交的原始目标字符串分类为 `model.TargetType`，规范化为统一形式，按“类型 + 规范化值”去重，并保留稳定顺序。支持 `domain`、`subdomain`、`ip`、`ip_range`、`cidr`、`asn`、`url` 七类；无法解析的输入不会中断流程，而是收集进 `Skipped` 返回给调用方展示。扩展型目标（`asn`/`cidr`/`ip_range`）的实际展开在 planner 中完成，不在本包。最重要的入口是 `Parse`、`ParseFile`、`Classify` 与 `Normalize`。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| target.go | `Classify`/`Normalize`/`Parse`/`ParseFile`，以及 `ParseRange`/`NormalizeRange` |
| target_test.go | 分类、规范化、范围错误、去重与文件解析测试 |

## 对外契约（Use this package）

- `Classify(raw string) (model.TargetType, error)`：按固定优先级判定类型——先匹配 `as[0-9]+`（ASN），含 `://` 视为 URL，含 `-` 且能按范围解析视为 `ip_range`，含 `/` 且能规范化为 CIDR 视为 `cidr`，能解析为 IP 则为 `ip`，最后按 FQDN 与 public suffix 区分 `domain`/`subdomain`。空串或无法识别返回错误。
- `Normalize(t model.TargetType, raw string) (string, error)`：按类型调用 `core/asset` 的规范化函数（`NormalizeFQDN`/`NormalizeIP`/`NormalizeCIDR`/`NormalizeURL`/`NormalizeASN`），`ip_range` 走本包的 `NormalizeRange`。未知类型返回错误。
- `Parse(inputs []string) (targets []*model.Target, skipped []Skipped)`：逐条分类、规范化、去重，生成带 `State=model.TargetStatePending` 的 `Target`。**从不返回错误**；非法输入进入 `skipped`。空输入返回 nil 切片的 `targets` 与 `skipped`。返回的 `Seq` 从 0 开始。
- `ParseFile(r io.Reader) (targets []*model.Target, skipped []Skipped, err error)`：按行流式读取，不把整个文件载入内存；单行上限 1 MiB。只有在读取出错时返回 `err`，解析失败仍然只进 `skipped`。
- `ParseRange(raw string) (netip.Addr, netip.Addr, error)`：解析 `start-end`，要求同地址族且 `start <= end`；`NormalizeRange` 输出规范化的 `start-end`。

## 状态与生命周期

本包无状态：`parser` 仅是函数内的临时累加器（`seen` map、`targets`、`skipped`、`seq`），调用结束即释放。不持有 goroutine、缓存或文件句柄。`ParseFile` 不关闭传入的 reader，生命周期由调用方管理。

## 不变量

1. 去重键是 `string(type) + "\x00" + normalizedValue`；同一地址在不同类型下（例如 `ip` 与 `cidr`）不会被误合并，但同一值的重复输入必须被去掉。
2. 输出顺序等于首次出现顺序，`Seq` 随首次出现递增；去重不会重排既有目标。
3. 解析失败永不致命：任何一行坏输入都只进入 `Skipped{Raw, Reason}`，不得导致 `Parse`/`ParseFile` 失败。
4. `Classify` 的判定优先级（ASN → URL → range → CIDR → IP → FQDN）是行为契约；调整顺序会让形如 `1.2.3.4-1.2.3.5` 或 `example.com/path` 的输入改变类型。
5. 本包不得引入网络或文件系统副作用；`golang.org/x/net/publicsuffix` 使用编译内置表，不触网。

## 依赖

- 出：`internal/core/asset`（规范化函数）、`internal/scanner/model`（目标类型与常量）。
- 入：`internal/service/scan.go`（把 API/CLI 目标解析为 model.Target）、`internal/service/screenshot.go`、`internal/mcp/tools_recon.go`、`cmd/xlens-bench/main.go`，以及 scheduler/planner 的测试。
- 红线：不得 import `internal/storage`、`internal/adapter`；扩展逻辑属于 planner。

## 失败模式与日志

本包不打日志。失败通过返回值表达：`Skipped.Reason` 携带人类可读原因（如 `unrecognized target`、`ip_range %q: end before start`），由 service 层汇总后决定是警告还是 400。`ParseFile` 的读取错误会包装为 `read targets: %w`。

## 测试

- `target_test.go`：`TestClassify`、`TestClassifyInvalid`、`TestNormalizeValues`、`TestParseRangeErrors`、`TestParseDedupesAndPreservesOrder`、`TestParseFile`。全部为纯内存测试，不依赖网络或外部二进制。
- 建议补充：IPv6 与 IPv4-mapped 地址、含路径/查询串 URL 的规范化、超长行的 `ParseFile` 边界。

## 已知限制与技术债

- `Parse` 返回 0-based `Seq`，而 planner 物化时会重排为 1-based；`Target.Seq` 在跨包使用时存在语义切换，见 [model README](../model/README.md)。
- `Classify` 用 `strings.Contains(s, "-")` 粗筛范围，域名中的连字符（`my-site.example.com`）会先尝试 `ParseRange` 再失败落到 FQDN，行为正确但多一次解析；注释已暗示这是快速判定。
- `ParseFile` 单行上限 1 MiB 为硬编码，超长行会被 Scanner 报错并以 `err` 返回（而非进入 `skipped`）。

## 延伸阅读

- [internal/scanner 层总览](../README.md)
- [internal/scanner/planner](../planner/README.md)：扩展型目标的展开与预算估算
- [internal/scanner/model](../model/README.md)：`Target`/`TargetType` 与状态值
- [docs/module-map.md](../../../docs/module-map.md)
