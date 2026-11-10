# internal/adapter/subfinder — 被动子域枚举适配器

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；仓库总览见 [README.md](../../../README.md)。
> 本包拥有 subfinder 的 runner 与选项；`*subrunner.Runner`、`*subrunner.Options` 不得出现在导出签名中。

## Summary

本包实现 `capability.SubdomainEnumerator` 的 `Enumerate(ctx, SubdomainQuery, emit)`：调用 subfinder 的被动数据源为单个根域枚举子域，并把每条结果归一化为 `capability.Subdomain{Host, Source}`。它不负责 DNS 验证（由 dnsx 的 resolve 阶段完成）、不负责去重与入库（reduce/merger）、不负责决定用哪些源（由 policy 的 `SubdomainOptions.Sources` 覆盖配置）。

对外最重要的符号：`New(Config, *slog.Logger) *Adapter`、`DefaultConfig()`、`ProvidersConfigured(providerConfig string) bool`。主链路位置是 `exec.Subdomain(subAd, base)` → 本包 → `worker` 的 emit。

## 文件清单

| 文件 | 职责 |
|---|---|
| adapter.go | `Config`/`Adapter`/`New`，`Enumerate`，`ProvidersConfigured`，`sourceTimeout` 与 `subRunner` 池化 |
| timeout_test.go | 只测 `sourceTimeout` 的取值边界 |

## 对外契约（Use this package）

`New(cfg Config, log *slog.Logger) *Adapter`：零值配置补齐 `Threads=10`、`TimeoutSec=60`、`MaxEnumMinutes=8`；`log == nil` 回退 `slog.Default()`；首次构造把 gologger 调到 Error。`Config` 字段：

- `ProviderConfig`：provider-config 路径，空则用 subfinder 默认查找。
- `Sources` / `ExcludeSources`：默认源与排除源，均为 `[]string`。
- `Threads` / `TimeoutSec`：单源线程数（默认 10）与每源 HTTP 超时秒数（默认 60）。
- `MaxEnumMinutes`：单域枚举总时长分钟数（默认 8）。

`ProvidersConfigured(path)` 判断被动源凭据是否可用：显式路径直接为真；否则检查 `~/.config/projectdiscovery/provider-config.yaml`、`provider-config.toml` 与 `/root/.config/...`。该结果在启动时写入 `service.SubfinderConfigured`，用于 `/capabilities` 与 MCP 如实报告子域覆盖能力。

`(*Adapter).Enumerate` 的参数语义：

- `q.Domain`：单个根域，每次调用只枚举一个域（exec 对多目标逐个调用）。
- `q.Sources`：非空时覆盖 `Config.Sources`；`ExcludeSources` 只来自配置。
- `q.Timeout`：job 级预算。非零时 `opts.Timeout = sourceTimeout(q.Timeout, cfg.TimeoutSec)`，即取 job 秒数与源超时的较小值，避免一个慢源吃掉整个 job；`MaxEnumerationTime` 仍为配置的分钟数。
- `q.Proxy`：只接受 `http`/`https`（`netx.Scheme` 判定）。socks5 等其它 scheme 会记 Warn（键 `proxy_scheme`）并直连；空值直连。

超时、限速与代理透传：超时如上；限速由上游 `internal/scanner/rate` 在 exec 层按 job 施加，本包不额外限速；代理写入 subfinder 的 `Options.Proxy`，仅作用于被动源的 HTTP API，不走 DNS。

返回与错误语义：所有命中通过 `emit(capability.Subdomain{Host, Source})` 流式返回，空 `Host` 的条目被丢弃。emit 返回的错误被暂存，在该域枚举结束后返回；`EnumerateSingleDomainWithCtx` 出错时，若 ctx 已取消返回 `ctx.Err()`，否则返回 `enumerate <domain>: %w`。

## 状态与生命周期

`Adapter` 持有 `cfg`、`log` 与 `runners *adapterpool.Pool[*subRunner]`。runner 与它的 `Options` 一起被池化，pool key 为 `sources|timeout|proxy` 的拼接；借出期间由当前 job 独占，因此可以直接替换 `opts.ResultCallback`（回调内用局部 mutex 保护 emit 与 emitErr）。runner 没有 Close，随进程存活或由 GC 回收。

## 不变量

1. 回调替换必须在 `Acquire` 与 `Release` 之间完成；越过 checkout 共享同一个 runner 会造成 `ResultCallback` 竞争。
2. pool key 必须包含 sources、timeout、proxy 三者，否则选项不同的 job 会拿到错误配置的 runner。
3. 单个 `Enumerate` 只处理一个域（exec 逐个调用）；批量语义由调用方保证。

## 依赖

- 出：`internal/capability`（契约）、`internal/adapter/adapterpool`（runner 复用）、`internal/netx`（代理 scheme）；PD 的 `subfinder/v2/pkg/runner`、`resolve`、`goflags`、`gologger`。
- 入：`cmd/xlens` 的 `buildExecutors` 与 `ProvidersConfigured` 启动检查；`internal/scanner/exec` 通过 `capability.SubdomainEnumerator` 使用。
- 红线：禁止 import `internal/api`、`internal/mcp`、`internal/service`。未发现违例。

## 失败模式与日志

- runner 构造失败：返回 `create subfinder runner: %w`，整个 job 失败（不会重试）。
- 单个域枚举失败：返回包错；ctx 取消优先返回 `ctx.Err()`。代理不支持时 Warn（键 `proxy_scheme`）并直连。
- 无凭据：本包不报错，`ProvidersConfigured` 为假时由 `cmd/xlens` 打印覆盖度告警（键 `hint`）。
- 引擎自身日志：gologger 级别被压到 Error，不向 stderr 刷屏。

## 测试

- `timeout_test.go`：`TestSourceTimeoutUsesShorterJobOrSourceLimit`，验证 `sourceTimeout` 的四种组合，无网络。
- 缺失：`Enumerate` 本身没有单测。建议用接口替换 runner 工厂，覆盖 pool key 拼接、emit 错误短路与 ctx 取消。

## 已知限制与技术债

- runner 永不关闭，也不设置 `MaxEnumerationTime` 之外的清理；长期运行的进程靠池化复用降低开销。
- `Enumerate` 的 emit 错误只在枚举结束后返回，subfinder 仍会把当次枚举跑完，取消不够及时。
- 源默认值在 `internal/config` 的 `adapters.subfinder.sources` 中维护并作为 `Config.Sources` 传入，两处需保持同步。

## 延伸阅读

- [../README.md](../README.md)：适配器层总览与能力映射。
- [../adapterpool/README.md](../adapterpool/README.md)：runner 独占复用。
- [../dnsx/README.md](../dnsx/README.md)：枚举结果的解析验证阶段。
- [../../../docs/module-map.md](../../../docs/module-map.md)：分层与依赖红线。
