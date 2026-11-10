# internal/adapter/fingerprintx — 端口服务协议指纹

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；仓库总览见 [README.md](../../../README.md)。
> 本包封装的是 `github.com/praetorian-inc/fingerprintx`（不是 ProjectDiscovery），但同样遵守适配器边界：PD/第三方类型不出包。

## Summary

本包实现 `capability.ServiceFingerprinter` 的 `Fingerprint(ctx, FingerprintQuery, emit)`：对已经发现的开放端口做非 HTTP 协议识别（ssh、mysql、redis、smtp 等），输出 `capability.FingerprintResult`。它不负责端口发现（naabu）、不负责 HTTP 身份（httpx + wappalyzergo）、不负责把结果写入资产（`internal/scanner/reduce` 的 `service_fingerprint` reducer）。

对外只有 `New(Config, *slog.Logger) *Adapter` 与 `Fingerprint`。主链路位置是 `exec.Fingerprint(fpAd, base)`，输入来自 `port_scan` 的 `model.PortRecord`。

## 文件清单

| 文件 | 职责 |
|---|---|
| adapter.go | `Config`/`New`、worker 池、目标解析、单目标扫描与 banner 提取 |
| adapter_test.go | 本地假 SSH 服务、坏目标跳过、ctx 取消 |

## 对外契约（Use this package）

`New(cfg Config, log *slog.Logger) *Adapter`。`Config`：

- `Timeout`：每目标握手超时，`<= 0` 默认 5s。
- `Concurrency`：每查询的 worker 数，`<= 0` 默认 25。
- `Verbose`：把引擎诊断输出到 stderr（测试用）。

`Fingerprint` 的 `capability.FingerprintQuery` 字段：

- `Targets`：`host:port` 字符串，`host` 必须是 IP 字面量（IPv6 用方括号形式）。非 IP、缺端口、端口为 0 的目标都会被跳过。
- `Timeout`：`> 0` 时覆盖 `Config.Timeout`，作为指纹握手的默认超时。
- `Concurrency`：`> 0` 时覆盖 `Config.Concurrency`。
- `Proxy`：**引擎不支持**。非空时记 Warn（键 `proxy`）后直连；ADR 0008 的约定是“不支持代理的引擎告警后直连”，扫描侧 egress guard 仍在 exec 层生效。

归一化：`FingerprintResult{IP, Port, Protocol, Transport, TLS, Version, Banner}`。`Protocol` 为小写协议名；`Banner` 从引擎 `Raw` JSON 的 `banner` 字段通用提取（不按插件分支）；`IP` 为空时回退到解析出的目标 IP。未识别的端口（`SimpleScanTarget` 返回 nil）视为正常，不 emit。

并发与取消：固定 worker 池从 channel 取目标；单目标错误（拒绝、重置、畸形 banner）只记 Debug 并继续。panic 被 recover 后记录 `"fingerprintx worker panic"` 并置失败标记。调度循环中 ctx 取消会关闭 channel、等待全部 worker 后返回 `ctx.Err()`。

## 状态与生命周期

本包无跨 job 状态：`Adapter` 只保存 `cfg` 与 `log`；worker 池、channel、失败标记都是每次调用的局部变量。没有引擎实例需要 Close。

## 不变量

1. `Targets` 必须已经是 IP:port；域名不得进入本包（端口阶段已解析并保留名字，但指纹只按 IP 连接）。
2. 单目标失败不得终止整批；只有 ctx 取消才能让 `Fingerprint` 返回错误。
3. 非 TCP 记录不进入本包（由 `exec.Fingerprint` 过滤），因为引擎的 UDP 路径是独立入口。
4. 代理非空必须告警，不能假装已生效。

## 依赖

- 出：`internal/capability`；`github.com/praetorian-inc/fingerprintx/pkg/{plugins,scan}`。
- 入：`cmd/xlens`（`buildExecutors`）、`internal/scanner/exec`（经 `capability.ServiceFingerprinter`）。
- 红线：禁止 import `internal/api`、`internal/mcp`、`internal/service`。未发现违例。

## 失败模式与日志

- 目标格式错误 / 端口非法：`parseTarget` 返回错误，`scanOne` 原样返回，worker 记为 Debug `"fingerprint target failed"`，继续下一个。
- 端口关闭或 banner 不可识别：`SimpleScanTarget` 返回错误或 nil，跳过。
- worker panic：Error `"fingerprintx worker panic"`，置失败标记。
- 代理：Warn `"fingerprintx engine has no proxy support; scanning directly"`，键 `proxy`。
- 失败标记为真时返回 `ctx.Err()`；ctx 未取消时该值为 nil（见技术债）。

## 测试

- `adapter_test.go`：`TestFingerprintSSH` 用本地 `net.Listen` 假 SSH 服务，`t.Skip("network listener test")` 可跳过；`TestFingerprintBadTargetsSkipped` 验证坏目标不致命；`TestFingerprintContextCancel` 验证取消返回错误。全部本地，不需要外网。

## 已知限制与技术债

- 包注释与 reducer 现状不一致：注释说 HTTP 族结果在下游被丢弃，但 `internal/scanner/reduce` 的 `Fingerprint` 只把 `http2` 归一成 http/https，并未丢弃 `http`/`https`。按现状 HTTP 协议指纹也会生成 service 资产，可能与 http_probe 的结论重复。属于疑似缺陷，需确认意图后修正注释或 reducer。
- worker panic 时方法返回 `ctx.Err()`，若 ctx 未取消则得到 nil；panic 只留在日志里，调用方会误以为成功。
- 不支持代理是引擎固有限制，未在 capability 层表达“代理不可用”，只能靠运行期告警。
- 目标解析要求 IP 字面量，若上游传入域名会整批跳过；目前依赖 `exec.Fingerprint` 先用 `PortRecord.IP` 组装目标。

## 延伸阅读

- [../README.md](../README.md)：适配器层总览。
- [../naabu/README.md](../naabu/README.md)：开放端口的生产者。
- [../httpx/README.md](../httpx/README.md)：HTTP 身份由谁负责。
- [../../../docs/module-map.md](../../../docs/module-map.md)：分层与依赖红线。
