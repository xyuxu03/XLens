# internal/adapter/asn — IP/ASN 归属查询适配器

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；仓库总览见 [README.md](../../../README.md)。
> 本包不实现 ASN 前缀的 CIDR 展开（交给 `internal/adapter/mapcidr` 与 planner），也不决定 ASN 目标的扫描策略。

## Summary

本包实现 `capability.ASNResolver`：`ResolveIP` 通过 Team Cymru 的 `origin.asn.cymru.com` TXT 记录查询某个 IP 的 ASN、国家、注册局与所属前缀；`ResolveASN` 通过 `as<号>.asn.cymru.com` 查询 ASN 的国家与组织名。它带进程内 24 小时缓存与全局 QPS 限速，适合扫描中反复出现的 IP。

它有两个消费方：`exec.ASN(asnAd)` 的 `asn_resolve` 能力（对 IP 目标逐个 `ResolveIP`），以及 `internal/service` 的 `expandASNs`（对 `ASN` 类型目标 `ResolveASN` 后用 `Prefixes` 展开成 CIDR）。对外符号：`New(Config, *slog.Logger) (*Adapter, error)`、`ResolveIP`、`ResolveASN`。

## 文件清单

| 文件 | 职责 |
|---|---|
| adapter.go | `Config`/`New`、TXT 查询封装、限速器、24h 缓存、两种 TXT 格式解析 |

## 对外契约（Use this package）

`New(cfg Config, log *slog.Logger) (*Adapter, error)`。`Config`：

- `Resolvers []string`：为空时使用 `dnsxlib.DefaultOptions.BaseResolvers`（公共 resolver），**不读** `/etc/resolv.conf`。
- `Timeout time.Duration`：单次 DNS 查询超时，`<= 0` 默认 10s。
- `QueriesPerMinute float64`：全局限速，`<= 0` 默认 60；内部 `rate.NewLimiter(qpm/60, 1)`，即每秒补充 `qpm/60` 个令牌、初始桶容量 1。

构造时创建只查 TXT 的 dnsx client（`MaxRetries: 2`）。构造失败返回 `create dns client: %w`，`cmd/xlens` 会降级：记录 Warn 并从 executor 表里删除 `asn_resolve`。

`(*Adapter).ResolveIP(ctx, ip string) (*capability.ASNRecord, error)`：`netip.ParseAddr` 校验后先查 `ipCache`（24h TTL）；未命中则 `limiter.Wait(ctx)`，把 IP 反转后拼 `.origin.asn.cymru.com` 查询。TXT 格式按 `ASN | prefix | country | registry` 解析（`parseOriginTXT`），`Prefixes` 只含这一条前缀，`Org` 为空。无记录返回 `no asn record for <ip>`，格式不符返回 `bad asn record ...`。

`(*Adapter).ResolveASN(ctx, asn uint32) (*capability.ASNRecord, error)`：同样先查 `asnCache`，再限速查询 `as<asn>.asn.cymru.com`。TXT 按 `ASN | country | registry | date | org` 解析（`parseASNTXT`），填充 `ASN`、`Country`、`Org`，**不填充 `Prefixes`**。无记录/格式错误返回对应错误。

超时、限速与代理：超时与 QPS 由本包的 `Config` 控制；job 的 ctx 只用于 `limiter.Wait` 与查询 select，不会缩短单次 DNS 超时。`ASNResolver` 契约没有代理字段，本包不支持代理，DNS 直连。

## 状态与生命周期

`Adapter` 持有 logger、`lookup` 函数、`*rate.Limiter`、`ipCache map[string]cachedASN` 与 `asnCache map[uint32]cachedASN`，两个 map 由同一 `sync.Mutex` 保护。缓存条目 24 小时后失效但不会主动清理，容量随查询过的 IP/ASN 增长。没有 Close；dnsx client 随进程存活。

## 不变量

1. 所有查询必须先过 `limiter.Wait(ctx)`，否则并发扫描会触发 Team Cymru 的限流/封禁。
2. 缓存命中与写回必须在同一把锁下完成；返回的 `*ASNRecord` 视为只读，调用方不得修改。
3. `ResolveIP` 的 TXT 字段顺序（ASN、prefix、country、registry）与 `ResolveASN` 的顺序（ASN、country、registry、date、org）不能混用。
4. 查询失败不得写入缓存，避免把临时网络错误固化 24 小时。

## 依赖

- 出：`internal/capability`；PD 的 `dnsx/libs/dnsx`（仅用其 DNS client 与 TXT 查询）；`golang.org/x/time/rate`。
- 入：`cmd/xlens`（构造并在失败时降级）、`internal/scanner/exec` 的 `exec.ASN`、`internal/service` 的 `expandASNs`（通过构造器注入的 `capability.ASNResolver`）。
- 红线：禁止 import `internal/api`、`internal/mcp`、`internal/service`。未发现违例。

## 失败模式与日志

- DNS 查询错误：原样返回，`exec.ASN` 对该 IP 跳过并继续；`expandASNs` 则把错误当成扫描校验错误返回。
- 无记录或格式错误：返回具名错误，不缓存。
- 限速等待被 ctx 取消：返回 `ctx.Err()`。
- panic：查询 goroutine recover 后转成 `asn dns panic: ...` 错误。
- 本包除构造外没有 slog 日志；启动失败由 `cmd/xlens` 记录 `"asn resolver disabled"`。

## 测试

无直接测试。建议补：`parseOriginTXT`/`parseASNTXT` 的字段顺序与缺字段、缓存命中与过期、限速等待的 ctx 取消（用注入的 `lookup`，不需要网络）。

## 已知限制与技术债

- **`ResolveASN` 不返回 `Prefixes`**：`parseASNTXT` 只填 `ASN`/`Country`/`Org`，而 `internal/service/scan.go` 的 `expandASNs` 依赖 `rec.Prefixes` 生成 CIDR 目标。按现状 ASN 类型目标会展开为空（或只保留原目标），属于疑似功能缺陷。修复方向：`ResolveASN` 额外查询 `origin` 或使用 whois/BGP 数据补前缀，或在 service 侧改用其他来源。
- resolver 默认值是公共 DNS 而非系统 resolver，与 dnsx 适配器的策略相反；在屏蔽出网 UDP/53 的环境中 ASN 查询会失败。
- 限速器的 burst 为 1，每个查询都要逐个等待，批量 ASN 展开会比较慢。
- 缓存无容量上限与淘汰，长时间运行会持续增长。

## 延伸阅读

- [../README.md](../README.md)：适配器层总览。
- [../mapcidr/README.md](../mapcidr/README.md)：ASN 前缀如何转为可扫描的 CIDR。
- [../dnsx/README.md](../dnsx/README.md)：另一套 DNS 解析策略（系统 resolver 优先）。
- [../../../docs/module-map.md](../../../docs/module-map.md)：分层与依赖红线。
