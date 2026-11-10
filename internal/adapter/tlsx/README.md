# internal/adapter/tlsx — TLS 证书采集与 SAN 提取

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；仓库总览见 [README.md](../../../README.md)。
> 本包是 ProjectDiscovery 边界：`tlsx.Service` 与 `clients.Response` 不得越过本包；不得 import `internal/api`、`internal/mcp`、`internal/service`。

## Summary

本包实现 `capability.TLSInspector`，把 tlsx 的证书探测结果转换为 `capability.TLSResult`，用于证书 CN/SAN、签发者、有效期、TLS 版本、套件、JARM/JA3、自签名与过期标记的采集。SAN 在下游会被反馈到 resolve 阶段扩展子域集。它不负责 DNS 解析、端口扫描、代理或认证透传，也不做证书信任判断。对外入口是 `New`（会在启动期校验服务可构建）与 `Inspect`；在 `cmd/xlens` 中注册为 `tls_inspect` 执行器，其输入来自 `model.TLSHost` 记录。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| adapter.go | `New`/`Inspect`/`connect`、`parseHostPort` 与 `toTLSResult`；按 `mode|sni|timeout` 池化 `*tlsx.Service` |

## 对外契约（Use this package）

- `New(cfg Config, log *slog.Logger) (*Adapter, error)`：`Config` 为 `Timeout`、`Retries`、`Concurrency`，零值分别落到 10 秒、2 次、16。构造时先用一次 `tlsx.New` 验证服务可创建，失败立即返回 `create tlsx service` 错误，避免运行期才发现。
- `Adapter.Inspect(ctx, q capability.TLSQuery, emit func(capability.TLSResult) error) error`：`q.Mode` 为空时用 `auto`；`q.Timeout` 非零覆盖适配器默认值；`q.Concurrency` 非零覆盖默认并发，且不超过主机数。服务实例按 `mode + "|" + SNI + "|" + timeout` 从 `adapterpool.Pool[*tlsx.Service]` 获取并归还。
- 主机输入接受 `host` 或 `host:port`（未写端口默认 443），由 `parseHostPort` 解析；全部无效时返回 `tlsx got no valid hosts`。逐个主机调用 `ConnectWithOptions`，单次连接失败只跳过该主机，不中断整批。
- `ctx` 取消后不再领取新主机，正在连接的 goroutine 通过 `select` 提前返回；收尾若上下文已取消则返回 `ctx.Err()`，否则返回首个 emit 错误。

失败降级：单主机失败静默跳过；worker panic 被 recover 并记为 `tlsx worker panic`，同时作为 emit 错误向上返回。结果中的 `SANs` 由 `SubjectAN` 与 `Domains` 合并；`IP`、`Ja3Hash`、`WildcardCert` 等字段直接映射 tlsx 响应。

## 状态与生命周期

`Adapter` 持有配置、logger 与一个 `adapterpool.Pool[*tlsx.Service]`。池按模式/SNI/超时惰性创建服务实例并复用，避免每个 job 重建；实例随进程存活，没有显式 `Close` 方法。`Inspect` 为每次调用启动至多 `concurrency` 个 worker goroutine，`jobs` 关闭并 `wg.Wait()` 后返回。

## 不变量

1. `adapterpool.Pool.Acquire` 之后必须 `Release`，否则池条目无法回收。
2. 池键必须包含 `mode`、`SNI` 和 `timeout`，否则不同握手策略会共用错误的服务实例。
3. 单主机错误不得使整批返回错误；只有 emit 错误或上下文取消才终止调用。
4. `TLSQuery` 没有 Proxy/Headers 字段，本包不得声称支持代理或认证透传。

## 依赖

- 出：`internal/capability`（`TLSQuery`/`TLSResult`/`TLSInspector`）、`internal/adapter/adapterpool`；外部为 `tlsx`、`goflags`、`gologger`。
- 入：`cmd/xlens`，用于注册 `tls_inspect`。
- 红线：不得 import `internal/api`、`internal/mcp`、`internal/service`；当前无违例。

## 失败模式与日志

服务创建失败返回包装错误；`parseHostPort` 对带冒号但无法 `net.SplitHostPort` 的输入（如未加方括号的 IPv6）直接丢弃；未解析出任何主机时返回固定错误。worker panic 使用 `tlsx worker panic` 日志键。单次握手失败只有 tlsx 内部日志，本包不逐个记录。

## 测试

- 无直接测试。建议补：`parseHostPort` 的表驱动测试、基于 httptest TLS 服务的 `Inspect` 聚合测试、上下文取消行为测试。

## 已知限制与技术债

- `parseHostPort` 把 `ip` 永远置空，导致 `TLSResult.IP` 始终为空；探针本身也不做主机名解析，IP 需由上游解析记录提供。建议后续用上游 IP 填充。
- `SANs` 由 `SubjectAN` 与 `Domains` 直接追加，未去重（httpx 路径有去重），可能产生重复 SAN。
- `Config.Timeout`/`Retries`/`Concurrency` 只来自平台配置，`cmd/xlens` 目前传空 `Config{}`，全部走默认值。
- 无代理支持；若策略要求 TLS 也走守卫代理，需要扩展 `TLSQuery` 与 tlsx 传输层，属于已知缺口。

## 延伸阅读

- [internal/adapter/httpx](../httpx/README.md)
- [internal/adapter/adapterpool](../adapterpool/README.md)
- [docs/module-map.md](../../../docs/module-map.md)
