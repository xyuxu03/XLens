# internal/adapter/naabu — 端口扫描适配器

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；仓库总览见 [README.md](../../../README.md)。
> naabu 的 `Options`、`HostResult`、`Port` 不得出现在导出签名中；对外只返回 `capability.PortResult`。

## Summary

本包实现 `capability.PortScanner` 的 `Scan(ctx, PortScanQuery, emit)`：把目标集合解析成 IP/CIDR/区间交给 naabu 做 connect 或 SYN 扫描，逐端口返回 `capability.PortResult`。它不负责选择端口覆盖（`internal/scanner/policy` 的 `ResolvePortPreset` 在启动时决定）、不负责把端口结果关联到资产（reducer）、不负责 HTTP 指纹（httpx/fingerprintx）。

对外最重要：`New(Config, *slog.Logger) *Adapter`、`Scan`、`resolvePortTargets`（未导出但决定目标语义）。主链路位置是 `exec.Port(portAd, base)` → 本包 → `worker` emit。

## 文件清单

| 文件 | 职责 |
|---|---|
| adapter.go | `Config`/`New`、目标解析与去重、naabu 选项映射、代理与 SYN 判定、结果发射 |
| adapter_test.go | `resolvePortTargets` 的系统 resolver 与名称保留 |

## 对外契约（Use this package）

`New(cfg Config, log *slog.Logger) *Adapter`。`Config`：

- `Rate`：每秒包数，`<= 0` 默认 1000。
- `Retries`：每端口重试，`<= 0` 默认 2。
- `Timeout`：**每端口 connect 超时**，`<= 0` 默认 3s。这是本包最容易被误用的字段。
- `ScanType`：`connect`/`syn`，空则为 naabu 的 `ConnectScan`。

`Scan` 的 `capability.PortScanQuery` 字段：

- `Targets`：IP、域名、CIDR 或 `start-end` 区间。域名用 Go 系统 resolver（`net.DefaultResolver.LookupIPAddr`，5 秒超时）解析，避免依赖 naabu 内建 DNS；无法解析的名字被跳过，空批次不是错误（直接返回 nil）。解析结果去重，并保留 `IP → 域名` 映射。
- `Ports` / `TopPorts`：两者都为空时退回 `80,443`（正常装配下 policy 已给出 `Ports` 或 `TopPorts`）。
- `Mode`：非空时覆盖 `Config.ScanType`。
- `Rate`：`> 0` 时覆盖 `Config.Rate`。
- `Timeout`：**故意不映射**到 naabu 的每端口 `Timeout`。`q.Timeout` 是 stage/job 预算，映射过去会让每个被防火墙 DROP 的端口停顿数分钟；job 预算由 ctx 承担。
- `Proxy`：仅 socks5 可用。非 socks5 记 Warn（键 `scheme`）后直连；`syn` 模式记 Warn 后直连；可用时把 URL 的 host 与 userinfo 分别写入 `Options.Proxy` / `Options.ProxyAuth`。

归一化：每个开放端口 emit `capability.PortResult{IP, Host, Port, Proto, TLS}`。`Host` 优先取 naabu 的 `HostResult.Host`（仅当它是非 IP 的真名），否则回填 `namesByIP[IP]`；下游 probe/TLS 用它做 SNI/Host。`Proto` 来自端口协议字符串，`TLS` 是 naabu 的 deprecated 字段透传。

生命周期：`nrunner.Runner` **每个 job 新建**（不做池化），`defer r.Close()`；扫描在独立 goroutine 中运行，ctx 取消时先 `Close` 再等待 goroutine 退出，最后返回 `ctx.Err()`。`OnResult` 回调内的 emit 由 mutex 串行化，emit 错误被记录并在扫描结束后返回。

## 状态与生命周期

`Adapter` 只持有 `cfg` 与 `log`，无跨 job 状态。每 job 的 runner、`namesByIP`、emit 状态都是局部的，job 结束即释放。gologger 级别由包级 `sync.Once` 设置一次。

## 不变量

1. `Config.Timeout` 只能是每端口超时，不能用来表达 job 预算。
2. 不可解析的域名必须跳过而不是让整批失败；空目标返回 nil 而非错误。
3. 代理只在 socks5 + connect 下启用，其它组合必须告警并直连（capability 契约注释与 ADR 0008 一致）。
4. 只把真正的域名写入 `PortResult.Host`；IP 字符串（含 IPv6 去括号形式）不能冒充主机名。
5. 每个 IP 的域名映射要保留，exec 会据此为同一 IP 的多个 vhost 扇出记录。

## 依赖

- 出：`internal/capability`、`internal/netx`（`netx.Scheme`）；PD 的 `naabu/v2/pkg/{runner,scan,result}`、`goflags`、`gologger`。
- 入：`cmd/xlens`（`buildExecutors`）、`internal/scanner/exec`（经 `capability.PortScanner`）。
- 红线：禁止 import `internal/api`、`internal/mcp`、`internal/service`。未发现违例。

## 失败模式与日志

- runner 构造失败返回 `create naabu runner: %w`；扫描错误在 ctx 未取消时返回 `naabu scan: %w`。
- panic：recover 后记录 `"naabu panic"`，转成 `naabu panic: ...` 错误。
- 代理降级：Warn，键 `scheme`；SYN 走代理同样 Warn 提示无法穿越。部分目标解析失败直接跳过，无日志。

## 测试

- `adapter_test.go`：`TestResolvePortTargetsUsesSystemResolverAndKeepsNames`、`TestResolvePortTargetsSkipsEmptyBatch`，使用注入的 lookup 函数，不触网；真实扫描没有单测。

## 已知限制与技术债

- `Config.ScanType` 的默认值取自 `nrunner.ConnectScan`，但 `Mode` 与 `nscan.TypeSyn` 的比较依赖 naabu 的字符串常量；若上游改变常量拼写，SYN 代理判定会失效。
- `PortResult.TLS` 透传的是 naabu 已标记 deprecated 的字段，用 `nolint:staticcheck` 压掉告警；长期应改为下游 TLS 阶段判定。
- 目标解析硬编码 5 秒超时，不遵循 `Config` 或 policy；每 job 新建 runner，大量小批次时存在重复初始化开销。

## 延伸阅读

- [../README.md](../README.md)：适配器层总览。
- [../fingerprintx/README.md](../fingerprintx/README.md)：端口发现之后的服务指纹。
- [../httpx/README.md](../httpx/README.md)：HTTP 侧探测。
- [../../../docs/module-map.md](../../../docs/module-map.md)：分层与依赖红线。
