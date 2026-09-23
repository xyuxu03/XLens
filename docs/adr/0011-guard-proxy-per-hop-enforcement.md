# ADR 0011: 逐跳 scope/egress 强制——每策略本地 Guard 代理

日期: 2026-09-23
状态: 已接受

## 背景

ADR 0008 建立了双层强制：入口校验 + 扫侧 packet 边界 guard。但审计（P0-1/P0-2）
发现该边界只覆盖**种子目标**，引擎的**二次请求**全部绕过：

- httpx `FollowRedirects`（10 跳）——302 到 `169.254.169.254`/内网照样取回；
- katana 爬取按 RDN 扩张，跨主机跳转不受 guard；
- nuclei 模板自行发任意请求；
- api_extract 裸 `http.Client`，不走项目代理、对 crawl 记录 URL 不 guard 直接 fetch。

同时 IP/CIDR 目标从不做 scope 检查（P0-3），policy 快照解码失败被吞（P0-4）。

## 决策

1. **Guard 代理（`netx.GuardProxy`）**：一个绑定 loopback 的 HTTP 正向代理，
   每个请求（绝对 URI 明文 HTTP 与 CONNECT 隧道）先过 `guard.hostAllowed` 再放行。
   引擎被指向该代理后，**重定向/爬取扩张/模板请求的每一跳**都被强制。
2. **按 (enforcement, upstream) 池化共享**（`exec/guardproxy.go`）：引擎池以
   proxy URL 为键（nuclei 引擎复用 13k 模板），每 job 给新 URL 会让池失效——
   故 guard 代理按策略指纹共享，而非每 job 一个。
3. **上游链**：真实代理（http/https/socks5）在 guard 代理之后链式承接，引擎侧
   永远只看到 `http://127.0.0.1:<port>`。
4. **注入范围**：HTTP 类能力 http_probe / crawl / vuln_scan / api_extract 四个
   executor 统一注入；raw-TCP 能力（naabu/tlsx）不走 HTTP 代理，其目标即种子
   （已被逐目标 guard）。nuclei 的非 HTTP 协议模板不经 HTTP 代理，由
   `restrict_local_network`（默认 true）兜底内网，残留缺口记录在案。
5. **IP/CIDR 纳入 scope**（P0-3）：guard 对 IP 调 `Scope.InScope(IP)`、对 CIDR 调
   新增的 `Scope.ContainsPrefix`（须**完全**包含）；无 scope CIDR 时沿用
   「IP 视为域名解析派生」语义放行——否则纯域名 scope 的项目无法端口扫描自己的
   解析结果。
6. **快照 fail-fast**（P0-4）：policy 快照解码失败即 job failed，绝不静默降级。
7. **nuclei `restrict_local_network` 默认 true**（P1-7）。
8. **panic 边界**（P1-1）：worker 的 executor 调用与全部适配器 goroutine 加
   recover，panic → 单 job 失败重试，不再拖垮进程。

## 后果

- scope/egress 双层强制从「仅种子」升级为「每一跳」，重定向 SSRF/打内网被切断。
- 所有 HTTP 引擎流量多经一跳 loopback 代理：本地开销小，但成为关键路径——
  由 `netx/guardproxy_test.go`（allow/deny/CONNECT/重定向/上游链）守护。
- guard 代理池按进程常驻、不随 job 回收（监听器极小）；长期增长记入 M12 清理项。
- nuclei raw-TCP 模板对「公网但越 scope」目标仍可能出站（HTTP 代理不承载 TCP），
  由目标级 guard + restrict_local_network 缓解，接受为已知限制。

## 修订记录

- 2026-09-23：初版（M8 随 ADR 0010 的前置安全基座落地）。
