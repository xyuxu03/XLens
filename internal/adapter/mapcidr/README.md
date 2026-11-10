# internal/adapter/mapcidr — CIDR 计算适配器

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；仓库总览见 [README.md](../../../README.md)。
> 本包是 planner 依赖的纯计算适配器：只实现 `capability.CIDRTool`，不参与 worker 执行，不访问网络。

## Summary

本包把 `github.com/projectdiscovery/mapcidr` 封装成 `capability.CIDRTool`，提供 CIDR 展开、IP 合并、区间转 CIDR、CIDR 相减、拆分与地址计数。调用方是 `internal/scanner/planner`：`planner.New(mapcidr.New())` 在规划阶段用 `Estimate`/`ShardCIDR` 估算与切分扩张目标，避免把超大网段直接塞给运行时。

它不负责目标解析与分类（`internal/scanner/target`）、不负责调度或执行（没有 `scheduler`/`pipeline` 的 executor）、不负责把展开结果落库。对外符号：`New() *Adapter` 与六个方法。注意：pipeline 中虽定义了 `cidr_expand` 能力名，但当前没有对应 executor，本包也不实现 `Scan`。

## 文件清单

| 文件 | 职责 |
|---|---|
| adapter.go | `Adapter` 与 `CIDRTool` 六个方法、前缀比较与 `net.IPNet` 转换 |
| adapter_test.go | Expand/Coalesce/RangeToCIDRs/Subtract/Split 的纯逻辑测试 |

## 对外契约（Use this package）

`New() *Adapter`：无参数、无状态，可安全并发调用（所有方法只使用局部变量）。

| 方法 | 语义 |
|---|---|
| `Expand(cidr string, limit int) ([]string, error)` | 解析前缀后按地址流展开；`limit > 0` 时最多返回 `limit` 个地址，`<= 0` 不限。非法 CIDR 返回 `parse cidr: %w`。 |
| `CoalesceIPs(ips []string) ([]string, error)` | 每个输入必须是单个 IP；按 v4/v6 映射为 /32 或 /128 前缀，调用 PD 的 `CoalesceCIDRs`，先输出 v4 再输出 v6 的字符串。非法 IP 返回 `parse ip %q`。 |
| `RangeToCIDRs(start, end string) ([]string, error)` | 把 IP 区间转成最小 CIDR 集合；失败返回 `ip range to cidr: %w`。 |
| `Subtract(from []string, remove []string) ([]string, error)` | 语义见下。 |
| `Split(cidr string, parts int) ([]string, error)` | `parts < 1` 返回 `parts must be >= 1`；否则调用 `SplitN`。 |
| `AddressCount(cidr string) (uint64, error)` | 直接转调 PD 的 `AddressCount`。 |

`Subtract` 的规则：先解析并 mask 两组前缀；若 allow 中的某个前缀被任一 deny 完全包含（`prefixContains`），整个丢弃；随后只保留“与剩余 allow 有交集”的 deny 前缀，交给 `RemoveCIDRs` 做实际切分。若没有任何可用 deny，直接返回剩余 allow 的字符串形式。这样既避免了对无关 deny 做无意义的集合运算，也保证被完全覆盖的网段不会残留。

归一化：所有返回值都是 CIDR 或 IP 字符串（`net.IPNet.String()` / `netip.Prefix.String()`），v4 与 v6 分离输出，不混排。出错时返回 `nil` 与包错。

超时、限速与代理：`capability.CIDRTool` 没有这些参数；本包不执行 I/O，也不感知 ctx（接口本身不带 ctx）。

## 状态与生命周期

本包无状态：`Adapter` 是空结构体，没有 goroutine、缓存或文件句柄。生命周期与调用方的 planner 相同，无 Close。

## 不变量

1. v4/v6 必须分开处理，且 `netip.Addr.Unmap()` 后再构造前缀，避免 4-in-6 地址被当成 /128。
2. `Subtract` 中“完全被 deny 覆盖的 allow 前缀”必须在进入 PD 运算前删除。
3. `Expand` 的 `limit` 必须能截断无限流；否则大网段会耗尽内存。
4. 本包不得引入网络访问或上下文，保持 planner 阶段纯计算。

## 依赖

- 出：`internal/capability`；`github.com/projectdiscovery/mapcidr`。
- 入：`cmd/xlens` 的 `planner.New(mapcidr.New())`；`internal/scanner/planner` 的 `Estimate`、`ShardCIDR`。测试与 e2e 测试也直接构造。
- 红线：禁止 import `internal/api`、`internal/mcp`、`internal/service`。未发现违例。

## 失败模式与日志

本包不记录日志。失败统一返回包装错误，由 planner 转成规划错误；没有任何降级或部分结果。由于是纯函数，排查只需检查输入字符串格式（CIDR 必须带前缀长度，IP 必须是单地址）。

## 测试

- `adapter_test.go`：`TestExpand`（含 limit 与非法 CIDR）、`TestCoalesceIPs`（v4/v6、非法 IP）、`TestRangeToCIDRs`、`TestSubtract`、以及 Split/AddressCount 的边界。全部纯内存。

## 已知限制与技术债

- `internal/scanner/pipeline` 定义了 `CapCIDRExpand` 能力，但没有 `exec` executor；本包只被 planner 用于规划期展开。若未来把 `cidr_expand` 作为独立阶段调度，需要新增 `exec` 构造器并确认不会与 planner 的展开重复。
- `Expand` 对 `limit <= 0` 完全放开，调用方必须自己保证传入有限网段或正数 limit。
- 依赖 PD 的 mapcidr 库；虽然本包只输出字符串，但仍是 PD 依赖，不能把本包引入 `internal/core` 或 `internal/capability`。

## 延伸阅读

- [../README.md](../README.md)：适配器层总览。
- [../asn/README.md](../asn/README.md)：ASN 查询如何产出 CIDR 目标。
- [../../scanner/planner/README.md](../../scanner/planner/README.md)：规划期的扩张估算与分片。
- [../../../docs/module-map.md](../../../docs/module-map.md)：分层与依赖红线。
