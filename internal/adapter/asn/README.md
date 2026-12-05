# internal/adapter/asn — IP/ASN 归属查询适配器

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；仓库总览见 [README.md](../../../README.md)。
> 本包不实现 ASN 前缀的 CIDR 展开（交给 `internal/adapter/mapcidr` 与 planner），也不决定 ASN 目标的扫描策略。

## Summary

本包实现 `capability.ASNResolver`：`ResolveIP` 通过 Team Cymru 的 `origin.asn.cymru.com` TXT 记录查询某个 IP 的 ASN、国家、注册局与所属前缀；`ResolveASN` 返回一个 AS 的完整画像——**公开数据源（固定 RIPEstat data API，`https://stat.ripe.net/data/announced-prefixes/data.json`）提供的已通告前缀列表，加上 Team Cymru `as<号>.asn.cymru.com` TXT 的国家与组织元数据**。它带进程内 24 小时缓存与全局 QPS 限速，适合扫描中反复出现的 IP。

它有两个消费方：`exec.ASN(asnAd)` 的 `asn_resolve` 能力（对 IP 目标逐个 `ResolveIP`），以及 `internal/service` 的 `expandASNs`（对 `ASN` 类型目标 `ResolveASN` 后用 `Prefixes` 展开成 CIDR）。对外符号：`New(Config, *slog.Logger) (*Adapter, error)`、`ResolveIP`、`ResolveASN`。

## 文件清单

| 文件 | 职责 |
|---|---|
| adapter.go | `Config`/`New`、TXT 查询封装、限速器、24h 缓存、两种 TXT 格式解析、`ResolveASN` 的前缀/元数据组合 |
| prefixes.go | 固定 RIPEstat announced-prefixes HTTPS 数据源：请求构造、HTTP/JSON/前缀校验、稳定去重与排序 |

## 对外契约（Use this package）

`New(cfg Config, log *slog.Logger) (*Adapter, error)`。`Config`：

- `Resolvers []string`：为空时使用 `dnsxlib.DefaultOptions.BaseResolvers`（公共 resolver），**不读** `/etc/resolv.conf`。
- `Timeout time.Duration`：单次 DNS 查询超时，`<= 0` 默认 10s。
- `QueriesPerMinute float64`：全局限速，`<= 0` 默认 60；内部 `rate.NewLimiter(qpm/60, 1)`，即每秒补充 `qpm/60` 个令牌、初始桶容量 1。一次 `ResolveASN`（前缀查询 + 元数据 TXT）只消耗一个令牌。
- `PrefixSourceURL string`：已通告前缀数据源覆盖（`prefixes.go` 测试与自建镜像用）；空值保持固定 RIPEstat 默认。它是数据面查询的端点覆盖，不是扫描边界参数。
- `HTTPTimeout time.Duration`：单次前缀 HTTP 请求超时，`<= 0` 默认 15s。
- `HTTPClient *http.Client`：前缀请求客户端注入点（测试用 httptest）；nil 时构造直连客户端。

构造时创建只查 TXT 的 dnsx client（`MaxRetries: 2`）。构造失败返回 `create dns client: %w`，`cmd/xlens` 会降级：记录 Warn 并从 executor 表里删除 `asn_resolve`。

`(*Adapter).ResolveIP(ctx, ip string) (*capability.ASNRecord, error)`：`netip.ParseAddr` 校验后先查 `ipCache`（24h TTL）；未命中则 `limiter.Wait(ctx)`，把 IP 反转后拼 `.origin.asn.cymru.com` 查询。TXT 格式按 `ASN | prefix | country | registry` 解析（`parseOriginTXT`），`Prefixes` 只含这一条前缀，`Org` 为空。无记录返回 `no asn record for <ip>`，格式不符返回 `bad asn record ...`。

`(*Adapter).ResolveASN(ctx, asn uint32) (*capability.ASNRecord, error)`：先查 `asnCache`（24h TTL），再 `limiter.Wait(ctx)` 一次，随后：

1. **前缀（必需）**：`fetchAnnouncedPrefixes` 走固定数据源（GET `?resource=AS<号>`，15s 超时、4 MiB 响应上限、非 200 报错、`status=="ok"` 校验、逐条 `netip.ParsePrefix` 校验且坏条目跳过、去重并字典序排序）。数据源失败（网络/HTTP/JSON/status/空结果）返回带上下文的错误——**绝不返回空成功**，`expandASNs` 会把它变成清晰的扫描创建错误。
2. **元数据（尽力而为）**：Team Cymru TXT 按 `ASN | country | registry | date | org` 解析（`parseASNTXT`），填充 `ASN`、`Country`、`Org`。查询失败/无记录/格式错误只 Warn 降级（Org/Country 为空），不否定已取到的前缀列表。
3. 成功结果组合后写缓存 24h；失败不写缓存。

前缀数据源查询是**纯数据面查询**：不经过项目 target scope、guard proxy 或任何 job 策略（适配器构造于启动期，契约也没有代理字段），不会把 ASN 元数据查询当成扫描目标。

超时、限速与代理：DNS 超时与 QPS 由本包的 `Config` 控制；job 的 ctx 只用于 `limiter.Wait`、HTTP 请求与查询 select。`ASNResolver` 契约没有代理字段，本包不支持代理，全部直连。

## 状态与生命周期

`Adapter` 持有 logger、`lookup` 函数、`announcedPrefixes` 函数、`*rate.Limiter`、`ipCache map[string]cachedASN` 与 `asnCache map[uint32]cachedASN`，两个 map 由同一 `sync.Mutex` 保护。缓存条目 24 小时后失效但不会主动清理，容量随查询过的 IP/ASN 增长。没有 Close；dnsx client 与 HTTP client 随进程存活。

## 不变量

1. 所有查询必须先过 `limiter.Wait(ctx)`，否则并发扫描会触发 Team Cymru / RIPEstat 的限流/封禁。
2. 缓存命中与写回必须在同一把锁下完成；返回的 `*ASNRecord` 视为只读，调用方不得修改。
3. `ResolveIP` 的 TXT 字段顺序（ASN、prefix、country、registry）与 `ResolveASN` 元数据的顺序（ASN、country、registry、date、org）不能混用。
4. 查询失败不得写入缓存，避免把临时网络错误固化 24 小时。
5. `ResolveASN` 的前缀列表只能来自真实数据源校验结果；前缀源失败必须报错，不允许用空列表或猜测值冒充成功。

## 依赖

- 出：`internal/capability`；PD 的 `dnsx/libs/dnsx`（仅用其 DNS client 与 TXT 查询）；`golang.org/x/time/rate`。
- 入：`cmd/xlens`（构造并在失败时降级）、`internal/scanner/exec` 的 `exec.ASN`、`internal/service` 的 `expandASNs`（通过构造器注入的 `capability.ASNResolver`）。
- 红线：禁止 import `internal/api`、`internal/mcp`、`internal/service`。未发现违例。

## 失败模式与日志

- DNS 查询错误：`ResolveIP` 原样返回，`exec.ASN` 对该 IP 跳过并继续；`ResolveASN` 的元数据查询失败只 Warn 降级（前缀保留）。
- 前缀数据源错误（网络/HTTP 非 200/JSON 解析/status 非 ok/无有效前缀）：`ResolveASN` 返回带 `AS<号>` 上下文的错误，`expandASNs` 把它当成扫描创建错误返回。
- 无记录或格式错误：返回具名错误（`ResolveIP`）或 Warn 降级（`ResolveASN` 元数据），不缓存。
- 限速等待被 ctx 取消：返回 `ctx.Err()`；前缀 HTTP 请求随 ctx 取消立即终止。
- panic：DNS 查询 goroutine recover 后转成 `asn dns panic: ...` 错误。
- 本包除 ResolveASN 的元数据降级 Warn 外没有其他常规日志；启动失败由 `cmd/xlens` 记录 `"asn resolver disabled"`。

## 测试

`adapter_test.go`（httptest + 注入的 `lookup`，全部无真实网络）：

- 前缀+元数据组合、去重/排序/坏条目跳过；
- 缓存命中不重复请求；
- 数据源失败（HTTP 500/404、status 非 ok、坏 JSON、无数据、空前缀、全坏前缀）一律报错且不缓存；
- 元数据故障/坏记录不影响前缀；
- ctx 取消及时传播；
- `parseAnnouncedPrefixes` 纯解析行为。

## 已知限制与技术债

- resolver 默认值是公共 DNS 而非系统 resolver，与 dnsx 适配器的策略相反；在屏蔽出网 UDP/53 的环境中 `ResolveIP` 会失败（`ResolveASN` 的前缀走 HTTPS，不受影响，只是缺元数据）。
- 限速器的 burst 为 1，每个查询都要逐个等待，批量 ASN 展开会比较慢。
- 缓存无容量上限与淘汰，长时间运行会持续增长。
- RIPEstat 是第三方公共服务的非合同接口；`PrefixSourceURL` 覆盖点可用于自建镜像或故障切换，但产品不内置多源 fallback。

## 延伸阅读

- [../README.md](../README.md)：适配器层总览。
- [../mapcidr/README.md](../mapcidr/README.md)：ASN 前缀如何转为可扫描的 CIDR。
- [../dnsx/README.md](../dnsx/README.md)：另一套 DNS 解析策略（系统 resolver 优先）。
- [../../../docs/module-map.md](../../../docs/module-map.md)：分层与依赖红线。
