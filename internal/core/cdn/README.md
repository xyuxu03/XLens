# internal/core/cdn — 用户可维护的 CDN 识别规则与不可变匹配器

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；仓库总览见 [README.md](../../../README.md)。
> 本包零 PD 依赖：只提供规则校验与纯内存匹配，不做 DNS/HTTP 探测，也不直接读数据库。

## Summary

`cdn` 定义自定义 CDN 规则（IP 前缀 + CNAME 后缀）及其编译产物 `Matcher`。规则在写入前用
`Rule.Validate` 规范化与严格校验；`NewMatcher` 把启用且合法的规则编译成不可变快照，
运行时匹配不需要访问规则存储。`MatchFunc` 是跨层共享的函数类型，可注入 reducer 或适配器。

它明确不负责：规则持久化（`internal/storage.CDNRepo`）、CRUD 与快照刷新（`internal/service.CDNService`）、
以及 DNS 解析/HTTP 探测本身。主链路位置：`internal/scanner/reduce` 与 `internal/adapter/{dnsx,httpx}`
在拿到解析/探测结果后调用匹配器，命中即产出 `cdn` 类型资产或标记 `IsCDN`。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| `cdn.go` | `Rule`、`Validate`、`NormalizeCNAMESuffix`、`MatchFunc`、`Matcher`、`NewMatcher`、`Match`。 |
| `cdn_test.go` | 规则校验、CNAME 后缀归一化、前缀/后缀匹配与边界用例。 |

## 对外契约（Use this package）

### 规则校验：`(*Rule).Validate() error`

会**原地修改**接收者：`Provider` 去空白并校验非空；`CIDRs` 逐条 `netip.ParsePrefix` 后取
`Masked().String()`，重复项直接丢弃；`CNAMESuffixes` 逐条走 `NormalizeCNAMESuffix`，重复项丢弃；
最后要求 CIDR 与 CNAME 后缀至少有一个非空。任一非法输入返回 error（不回写部分结果之外的状态）。
注意 `Enabled=false` 的规则也能通过校验——是否参与匹配由 `NewMatcher` 决定。

### 后缀归一化：`NormalizeCNAMESuffix(string) (string, error)`

小写、去空白，去掉一个前导点和尾点（`cdn.example.net` 与 `.cdn.example.net` 等价）；长度 ≤253，
每个 label 非空且 ≤63，拒绝空白及 `/ \ : @ [ ] *` 字符。

### 匹配器：`NewMatcher(rules []Rule) *Matcher` 与 `(*Matcher).Match(ips, cnames []string) (provider string, ok bool)`

`NewMatcher` 只编译 `Enabled` 且 `Validate` 通过的规则；持久化层里的坏行被防御性跳过
（正常写入已在 service 层校验）。`Matcher` 无锁、不可变，可并发调用。

`Match` 对 nil 接收者返回 `("", false)`。输入 `ips` 可含 A/AAAA，支持 `[v6]` 括号并去掉 zone；
`cnames` 会小写、去尾点、忽略空串。匹配顺序是规则在入参中的顺序，每条规则先查 IP 前缀再查 CNAME，
返回**第一条命中规则**的 `Provider`。DNS 后缀匹配是 label-aware 的：`notcdn.example.net` 不会命中
`cdn.example.net`。

### 注入：`type MatchFunc func(ips, cnames []string) (provider string, ok bool)`

`service.CDNService.Match` 的方法值可直接传给 `reduce.SetCDNMatcher` 或适配器的 `SetMatcher` hook。

## 状态与生命周期

本包无包级状态。`Matcher` 是构造后只读的快照；刷新由 `internal/service.CDNService` 在
CRUD 后调用 `Reload` 完成（`sync.RWMutex` 保护指针替换），旧快照在并发读取结束后自然回收。

## 不变量

1. **匹配器只含启用且合法的规则**：`NewMatcher` 必须过滤 `!Enabled` 与 `Validate` 失败项；
   否则一条坏规则会破坏整库匹配。
2. **规则先规范化再入库**：`CIDR` 必须是以 `Masked()` 形式存储的规范前缀，CNAME 后缀必须是
   小写无点形式；否则去重与匹配行为不一致。
3. **label-aware 后缀匹配**：CNAME 只能按完整 label 边界匹配，禁止裸 `strings.HasSuffix(name, suffix)`。
4. **首条命中即返回**：规则顺序影响结果；同一 IP/CNAME 命中多条时以先出现者为准。
5. **不改动入参**：`Match` 只读取 `ips`/`cnames`，调用方可复用切片。

## 依赖

- 出：标准库 `fmt`、`net/netip`、`strings`、`time`、`unicode`。
- 入：`internal/adapter/{dnsx,httpx}`（探测时标记 CDN）、`internal/scanner/reduce`（`SetCDNMatcher`）、
  `internal/service/cdn.go`（CRUD + 快照）、`internal/api/cdn.go`（REST）、`internal/storage/{cdn_repo,mem}`。
- 红线：不得 import ProjectDiscovery；不得直接依赖 storage/service。

## 失败模式与日志

- 非法规则 → `Validate` 返回描述性 error（`provider is required`、`invalid cidr %q`、`invalid cname suffix %q` 等），
  API 层据此返回 400。
- 持久化中的坏规则 → `NewMatcher` 静默跳过，无日志；排查需对比 `cdn_rule` 表与 `NewMatcher` 的校验条件。
- 匹配未命中 → 返回 `("", false)`，调用方按“非 CDN”处理，不视为错误。

## 测试

- `cdn_test.go`：覆盖 CIDR 归一化/去重、后缀两种写法、label-aware 边界（`notcdn...`）、禁用规则跳过、
  IPv6 括号与 zone、nil matcher。纯内存，无外部依赖。

## 已知限制与技术债

- `Validate` 会修改传入的 `Rule`，调用方需接受“校验即归一化”的副作用；存储层再次校验时幂等。
- 匹配是线性扫描全部规则，规则数量很大时可考虑按后缀/前缀索引；当前规模下够用。
- `Rule.Provider` 只去空白，不做大小写统一，展示名可能因录入而异。

## 延伸阅读

- [internal/core 层总览](../README.md)
- [fingerprint 指纹规则库](../fingerprint/README.md)
- [internal/scanner/reduce](../../scanner/reduce/README.md)
- [模块地图](../../../docs/module-map.md)
