# internal/adapter/dnsx — DNS 解析、CDN 与通配符判定

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；仓库总览见 [README.md](../../../README.md)。
> dnsx 的 `DNSData` 等 PD 类型只在本包内部流转；对外只返回 `capability.ResolveResult`。

## Summary

本包实现 `capability.DomainResolver`：`Resolve` 对一批名字做 A/AAAA/CNAME/PTR 查询并附带 CDN 与通配符判定，`IsWildcard` 供调用方复用同一判定。它还提供可选的 bulk 加速路径（`WithAccelerator`）与自定义 CDN 规则注入（`SetMatcher`），但加速器与 matcher 都是可选的、由外部装配。它不负责决定要解析哪些名字（resolve 阶段输入由 planner/exec 生成）、不负责去重入库（reducer）、不直接代理 DNS 流量（capability 契约没有 Proxy 字段）。对外最重要：`New(Config, *slog.Logger) (*Adapter, error)`、`Resolve`、`IsWildcard`、`WithAccelerator`、`SetMatcher`。主链路位置是 `exec.Resolve(dnsAd, base)`。

## 文件清单

| 文件 | 职责 |
|---|---|
| adapter.go | 配置、client 池、`Resolve`/`IsWildcard`、系统 resolver 发现、CDN 合并、bulk 加速分支 |
| accel_test.go | 假加速器的委派、失败回退、空命中集、原生路径 |
| cdn_test.go | `applyCustomCDN` 与内建结果的合并 |
| resolvers_test.go | `/etc/resolv.conf` 读取、端口默认、显式 resolver 优先 |
| types_test.go | 默认查询类型 A+AAAA、显式类型原样保留、pool key 与默认列表一致 |

## 对外契约（Use this package）

`New(cfg Config, log *slog.Logger) (*Adapter, error)`。`Config`：`Resolvers []string`、`Timeout time.Duration`、`MaxRetries int`、`Concurrency int`。零值默认 `Timeout=5s`、`MaxRetries=4`、`Concurrency=16`。`Resolvers` 为空时读 `/etc/resolv.conf`（`readSystemResolvers`），再退回 `dnsxlib.DefaultOptions.BaseResolvers`；选中的 resolver 会写回 `cfg.Resolvers`，保证原生与加速路径一致。`base` client 固定 A 查询、`Hostsfile: true`、`OutputCDN: true`，用于 `CdnCheck` 与 `IsWildcard`。

`(*Adapter).Resolve(ctx, capability.ResolveQuery, emit func(capability.ResolveResult) error) error`：

- `q.Names`：待解析名字；`q.Types` 空则默认 `["A", "AAAA"]`（两个地址族，IPv6-only 名字也能解析；bulk 加速路径 bulkdns 本就查 A+AAAA，pool key 由同一默认列表推导，保持一致），非法类型返回 `bad question type %q`；显式给出的 `q.Types`（如 `["A"]`、`["PTR"]`）原样保留，其他记录类型行为不变。
- `q.Resolvers` 空则用配置值，再空则重新发现系统 resolver。
- `q.Timeout` 是单次查询超时（不是 job 预算）；`q.Concurrency` 是 worker 数，最终会 clamp 到 `[1, len(names)]`。
- `q.CDNCheck` 为真时对命中 IP 调用内建 `CdnCheck`；`q.DropWildcard` 为真时对父 zone 调用 `IsWildcard` 并置 `Wildcard`。本包不读取代理。

归一化：`ResolveResult{Name, IPs(A+AAAA), CNAME(首个), PTRs, IsCDN, CDNName, Wildcard}`。完全没有 A/AAAA/CNAME/PTR 的名字视为 NXDOMAIN，直接跳过，不 emit。bulk 加速的命中集同样逐个走 `resolveOne` 补全，因此 CDN/通配符门禁不会被跳过。

`(*Adapter).IsWildcard(ctx, domain)`：生成随机前缀探测名，查到任意地址即判通配；结果按域缓存 10 分钟（`wildcardEntry`）。ctx 取消返回 `ctx.Err()`。

options-hash 池化：client 按 `resolvers|types|timeout` 分桶（`adapterpool.Pool[*dnsxlib.DNSX]`），每个 job 独占一个 client；`QueryAll: true`、`OutputCDN: q.CDNCheck`。注意 `OutputCDN` 参与构造结果，但**没有进入 pool key**，同一组 resolvers/types/timeout 下先以 `CDNCheck=false` 构造的 client 会被后续 `CDNCheck=true` 的 job 复用。

bulk 加速：`WithAccelerator(acc, min)` 在 `len(names) >= min` 时先调用 `acc.BulkResolve(ctx, names, resolvers)`。加速器失败时记 Warn 并回退原生路径；ctx 已取消则直接返回 `ctx.Err()`；加速器返回空命中集时视为最终答案（整批 NXDOMAIN），不再跑原生。命中集按名字排序后逐个补全。`cmd/xlens` 以 `dnsAd.WithAccelerator(bulkResolver, 200)` 装配，阈值 200。

`SetMatcher(cdn.MatchFunc)`：注入自定义 CDN 快照；内建命中的 provider 优先，自定义规则只补空。该 matcher 由启动期一次性写入，运行期不再变更。

## 状态与生命周期

`Adapter` 持有 `base` client、`clients` 池、`wildcard` map（互斥锁保护，10 分钟 TTL）、`acc`/`accMin` 与 `cdnMatcher`。没有 Close 方法，client 随进程存活或由 GC 回收。`wildcard` 只增不减，直到条目过期后仍占位。

## 不变量

1. 无应答不是错误：NXDOMAIN/空响应的名字必须跳过，否则暴力枚举候选会污染资产图。
2. A 与 AAAA 都要保留（`append(append(...))`），否则 IPv6 CDN 前缀匹配会失效。
3. 加速路径只能替代“批量发现命中集”，逐条补全必须回到原生 `resolveOne`。
4. `emit` 错误必须终止后续发射并在方法末尾返回。

## 依赖

- 出：`internal/capability`、`internal/adapter/adapterpool`、`internal/core/cdn`（`cdn.MatchFunc`）；PD 的 `dnsx/libs/dnsx`、`retryabledns` 与 `miekg/dns`。
- 入：`cmd/xlens`（构造、`WithAccelerator`）、`internal/scanner/exec`（经 `capability.DomainResolver`）。
- 红线：禁止 import `internal/api`、`internal/mcp`、`internal/service`。未发现违例。

## 失败模式与日志

- 单名查询失败或无应答：跳过，不中断批次。worker panic 时 recover 并记录 `"dnsx worker panic"`，转成 `dnsx panic: ...` 错误。
- bulk 加速失败：Warn `"bulk acceleration failed, falling back to native resolve"`，键 `err`；加速结果 emit 失败记 `"emit accelerated result failed"` 并继续。
- 构造 client 失败：返回 `create dnsx client: %w`。

## 测试

- `accel_test.go`：`TestAcceleratorDelegation`、`TestAcceleratorFallback`、`TestAcceleratorEmptyHitSetIsFinal`、`TestNativeResolveStillWorks`，使用假加速器；原生路径可能触网，断言只看名字前缀。
- `cdn_test.go`：`TestApplyCustomCDN`，纯逻辑；`resolvers_test.go`：临时文件与缺失文件路径，无网络。

## 已知限制与技术债

- `OutputCDN` 未进入 pool key（见上），是疑似正确性缺口：同一池中首次构造的 client 可能让后续 `CDNCheck=true` 的 job 拿不到 CDN 判定。建议把 `OutputCDN` 加入 key。
- `SetMatcher` 在仓库内没有装配点：`cmd/xlens` 只调用了 `reduce.SetCDNMatcher`。自定义 CDN 规则目前经 reducer 生效，dnsx 自身的 `SetMatcher` 是未被使用的钩子。
- 系统 resolver 默认值优先于公共 resolver（兼容屏蔽出网 UDP/53 的环境，容器内无 `/etc/resolv.conf` 时回退公共 resolver）；`wildcard` 缓存无容量上限。

## 延伸阅读

- [../README.md](../README.md)：适配器层总览。
- [../bulkdns/README.md](../bulkdns/README.md)：批量加速器的实现与 DoH 回退。
- [../adapterpool/README.md](../adapterpool/README.md)：client 复用规则。
- [../../../docs/module-map.md](../../../docs/module-map.md)：分层与依赖红线。
