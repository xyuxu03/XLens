# internal/adapter/bulkdns — 大批量 DNS 加速器（DoH 优先）

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；仓库总览见 [README.md](../../../README.md)。
> 本包不是能力适配器：它只实现 dnsx 内部使用的 `bulkAccelerator` 形状（`BulkResolve`），不实现 `internal/capability` 的任何接口。

## Summary

本包为大批量暴力枚举提供纯 Go 的解析加速：用 worker 池 + 共享信号量把整批名字发到公共 DNS-over-HTTPS 端点（默认 Google 与 Cloudflare），失败时回退操作系统 resolver；也可显式选择系统 resolver 或自定义 resolver。它只返回“有应答的名字 → A/AAAA 地址”命中集，CNAME、CDN、通配符等正确性门禁仍由 dnsx 的 `resolveOne` 逐条补全。

它取代了旧的外部 massdns 二进制：没有子进程、没有临时文件、无需安装。对外符号：`New`、`BulkResolve`、`WithSystemResolver`、`WithDNSOverHTTPS`。装配点是 `cmd/xlens` 的 `bulkdns.New(...)` 加 `dnsAd.WithAccelerator(bulkResolver, 200)`。

## 文件清单

| 文件 | 职责 |
|---|---|
| bulkdns.go | `Accelerator`、DoH/系统/自定义 resolver 三种查询策略、共享并发闸门 |
| bulkdns_test.go | 并发上限、DoH 解析、DoH 端点故障切换（全部 `httptest`） |

## 对外契约（Use this package）

`New(log *slog.Logger, concurrency int) *Accelerator`：`concurrency <= 0` 默认 64；内部 `sem` 容量等于该值并被所有 `BulkResolve` 调用共享。`maxRetries` 固定为 2。

`(*Accelerator).WithSystemResolver() *Accelerator`：改用 `net.DefaultResolver`（遵循 OS resolver 与缓存），适用于公网 DNS 不可达的服务器/VPN 环境。

`(*Accelerator).WithDNSOverHTTPS(endpoints ...string) *Accelerator`：启用 DoH。不传端点时使用 `https://dns.google/resolve` 与 `https://cloudflare-dns.com/dns-query`。内部 HTTP client 超时 5s、`ForceAttemptHTTP2`、`MaxIdleConns=128`、`MaxIdleConnsPerHost=64`。该调用同时置 `system=true`，作为所有 HTTPS 端点失败后的兜底；DoH 始终优先。显式传入的 `resolvers` 参数在 DoH/系统模式下被忽略（由策略选择，不会混合）。

`(*Accelerator).BulkResolve(ctx, names, resolvers []string) (map[string][]string, error)`：

- `names` 为空返回空 map 与 nil error。
- 策略选择顺序：`doh` → `system` → `retryabledns`。未启用前两者时用 `retryabledns.New(resolvers, maxRetries)` 对每个名字查询 A+AAAA；`resolvers` 为空则用 retryabledns 自带的公共 resolver。
- 并发：weighter 数为 `min(concurrency, len(names))`，每个查询在共享 `sem` 下执行，避免多个 job 叠加成数百并发把主机 resolver 打爆。
- 结果只包含有地址应答的名字；单名错误、空应答被静默跳过。
- ctx 取消：停止投递并返回**已收集的部分命中集**与 `ctx.Err()`。其它情况一律返回 `nil` error 与完整命中集（没有“部分失败”错误）。

DoH 细节：`queryDoH` 先查 A 再查 AAAA 并合并；每次 A/AAAA 查询按 `dohNext` 原子计数轮换端点顺序，某个端点 HTTP 非 200、DNS `SERVFAIL`/`REFUSED` 或解析失败时尝试下一个。全部失败且 `system=true` 时回退 `querySystem`（单名 3s 超时）。`queryDoHType` 只接受 `Answer.Type` 与查询类型一致且 `net.ParseIP` 成功的记录。

## 状态与生命周期

`Accelerator` 持有 logger、`concurrency`、`maxRetries`、`sem`、策略布尔值、DoH 端点列表、HTTP client 与轮换计数器。没有 Close；HTTP client 的连接池随进程存活。可被多个 dnsx job 并发调用，`sem` 是跨调用的全局闸门。

## 不变量

1. `sem` 必须被所有 `BulkResolve` 共享，否则并发会退化为“每 job 独立 N 并发”。
2. 只有“有地址应答”的名字才进命中集；否则 dnsx 会把 NXDOMAIN 当资产。
3. DoH/系统模式下忽略显式 resolvers 是刻意行为，不能偷偷混用两套解析来源。
4. ctx 取消必须返回 `ctx.Err()`，且允许携带部分结果；调用方（dnsx）会直接返回该错误，不再回退原生路径。

## 依赖

- 出：仅标准库 + `github.com/miekg/dns`、`github.com/projectdiscovery/retryabledns`。
- 入：`internal/adapter/dnsx` 通过 `bulkAccelerator` 接口使用；`cmd/xlens` 负责构造与阈值装配。
- 红线：禁止 import `internal/api`、`internal/mcp`、`internal/service`。未发现违例。

## 失败模式与日志

- DoH 端点失败：逐个尝试，全部失败后回退系统 resolver；不记日志（避免大批量刷屏）。
- 系统 resolver 单名失败：跳过该名，继续。
- 自定义 resolver 初始化失败：`BulkResolve` 返回错误，dnsx 记 Warn 并回退原生解析。
- 没有代理支持：DoH HTTP 请求直连；当前调用链不向本包传代理。

## 测试

- `bulkdns_test.go`：`TestBulkResolveSharesConcurrencyAcrossCalls` 用假查询验证跨调用并发不超过容量；`TestBulkResolveDNSOverHTTPS` 用 `httptest` 假 DoH 验证 A+AAAA 合并与 NXDOMAIN 过滤；`TestDNSOverHTTPSFailover` 验证坏端点切换到好端点。全部本地。

## 已知限制与技术债

- DoH 结果没有负缓存或 TTL 感知，重复调用会重复查询。
- 没有对 DoH JSON 之外的线格式（wireformat）支持；公共端点若调整响应格式会直接失败。
- 无代理支持；若部署要求所有出站走代理，DoH 路径需要额外改造。
- 命中集只用于“是否存在”，A/AAAA 地址最终仍以 dnsx 原生查询为准；加速器返回的 IP 不会直接进入结果，仅用于筛选。

## 延伸阅读

- [../README.md](../README.md)：适配器层总览。
- [../dnsx/README.md](../dnsx/README.md)：加速器如何被调用与补全。
- [../subfinder/README.md](../subfinder/README.md)：子域候选的上游来源。
- [../../../docs/module-map.md](../../../docs/module-map.md)：分层与依赖红线。
