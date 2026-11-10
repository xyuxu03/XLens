# internal/netx — 统一出站代理抽象与作用域守卫代理

> 分层与依赖红线见 [docs/module-map.md](../../docs/module-map.md)；仓库总览见 [README.md](../../README.md)。
> 只做代理解析、transport 构造与 loopback 转发，不持有扫描策略，也不决定“允许访问谁”。

## Summary

本包是统一出站代理层（ADR 0008）：一个代理 URL（`http://`、`https://`、`socks5://`）解析一次，即可导出为 `*http.Transport` 或原始 TCP 的 `proxy.Dialer`；`GuardProxy` 则是绑定 `127.0.0.1:0` 的本地前向代理，对每个明文请求或 `CONNECT` 隧道调用调用方的 `allow(hostport)`，把作用域与出站边界执行到“每一跳”。它不管理代理池（在 `internal/service/proxy.go`）、不生成 allow 规则（由执行器注入），位于执行器的网络出口处。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| netx.go | `Validate`、`Transport`、`Dialer`、`Scheme`、`SupportedSchemes` |
| guardproxy.go | `GuardProxy` 监听、允许判定、明文转发、`CONNECT` 隧道与上游链路 |
| netx_test.go / guardproxy_test.go | URL 校验、transport/dialer、允许/拒绝、CONNECT、重定向第二跳、上游链路 |

## 对外契约（Use this package）

| 入口 | 行为与语义 |
|---|---|
| `Validate(proxyURL string) error` | 空串合法（禁用代理）；支持 http/https/socks5；scheme 不支持或缺 host 报错 |
| `Transport(proxyURL string) (*http.Transport, error)` | 空串返回普通 transport；http/https 用 `http.ProxyURL`（CONNECT）；socks5 要求 `proxy.ContextDialer`。调用方拥有返回值 |
| `Dialer(proxyURL string) (proxy.Dialer, error)` | 空串返回 `proxy.Direct`；非 socks5 报错（应改用 `Transport`） |
| `Scheme(proxyURL string) string` | 小写 scheme；空串或解析失败返回 `""` |
| `StartGuardProxy(allow func(hostport string) bool, upstream string) (*GuardProxy, error)` | `allow` 为 nil 报错；`upstream` 为空直连，否则链路上游。绑定 loopback 随机端口并异步 Serve |
| `(*GuardProxy).URL()` / `Close()` | 交给引擎的代理地址（`http://127.0.0.1:<port>`）；关闭 server 与监听 |

不允许的目标返回 403（正文含 `xlens guard proxy: destination out of scope/egress`），上游失败返回 502；明文转发剥离 hop-by-hop 头，`CONNECT` 回 `200 Connection Established` 后双向拷贝。

## 状态与生命周期

`GuardProxy` 持有 listener、`*http.Server`、allow 回调、上游字符串、明文 transport 与（socks5 时）`proxy.Dialer`；`StartGuardProxy` 启动一个 Serve goroutine，`Close` 停止监听，已建隧道随两端关闭。`Transport`/`Dialer` 返回值由调用方管理与复用。

## 不变量

1. `Validate` 把空串视为合法是全局约定：所有构造函数依赖“空 = 直连/禁用”；原始 TCP 只有 socks5 能承载，`Dialer` 遇 http/https 必须报错。
3. `GuardProxy` 只接受非 nil `allow`，且判定必须在转发/建隧道之前，否则作用域边界失效（P0-1/P0-2）。
4. `CONNECT` 后必须处理读缓冲（`bufferedConn`），否则会吞掉上游预读的 TLS 字节。

## 依赖

- 出：`golang.org/x/net/proxy` + 标准库；入：`internal/service/proxy.go`、`internal/scanner/exec/guardproxy.go`、`internal/adapter/{httpfuzz,subfinder,apiextract,naabu}`；红线：不得反向依赖 adapter/service/scanner。

## 失败模式与日志

非法 URL → 构造函数返回错误，服务层拒绝保存；目标被拒 → 403；上游不可达/拒绝 CONNECT → 502 或 `upstream CONNECT refused: <status>`。本包无 slog 输出，诊断依赖状态码与调用方日志。

## 测试

- `netx_test.go`：`TestValidate`、`TestTransport`、`TestDialer`、`TestScheme`；`guardproxy_test.go`：明文允许/拒绝、CONNECT 允许/拒绝、重定向第二跳拦截、上游链路。使用 `httptest` 与本地 listener，不访问外网。

## 已知限制与技术债

- 不做 TLS 中间人，`CONNECT` 只看 host:port；URL 路径级策略不适用于 HTTPS。`httpConnectTunnel` 以状态行包含 “ 200” 判断成功，未严格解析状态码；明文转发只剥离固定 `hopHeaders`，未处理 `Connection` 头动态列出的扩展 hop 头。
- 上游 `https://` 代理未提供自定义 CA/证书配置入口。

## 延伸阅读

- [internal/scanner/exec/README.md](../scanner/exec/README.md)：守卫代理如何接到执行器；[internal/service/README.md](../service/README.md)：代理池与平台代理选择；[docs/module-map.md](../../docs/module-map.md)：分层与依赖红线。
