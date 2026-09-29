# ADR 0013: 认证扫描收口（api_extract 传输层注入 + katana headless）与 traffic_capture 进流水线

日期: 2026-09-29
状态: 已接受

## 背景

现状盘点（2026-09-29）确认了两个缺口：

1. **认证面不完整**：批次 2 已把项目/扫描级 auth（headers/cookies）注入
   http_probe / crawl(katana) / vuln_scan(nuclei)，但 **api_extract 的 spec 探测
   fetch 不带认证**——session 保护后的 `/openapi.json`、GraphQL introspection
   全部静默 401。同时 katana SDK 自带 headless 引擎（go-rod，JS 渲染）从未
   接线，SPA 路由对爬虫不可见。
2. **traffic_capture 只能当后台代理**：能力注册表在 ADR 0006 就占位了
   `traffic_capture`（Input=crawl_roots → Output=crawl_records），但没有任何
   executor——自定义 pipeline 引用即报 "no executor"。

## 决策

### A. 认证扫描收口

1. **api_extract 传输层注入**：`capability.ExtractQuery.Headers` +
   `apiextract` adapter 的 `headerTransport`（RoundTripper 包装）——一个注入点
   覆盖所有 extractor fetch（openapi/graphql/js/secrets），不逐个改动。
   Cookie 泄漏面与其它引擎一致（guard 代理在逐跳层面限定范围）。
2. **katana headless 接线**：`adapters.katana.headless`（默认 false）+ 扫描级
   `crawl.headless`（bool on-only overlay，与 FormExtraction 同语义）。
   vendored katana v1.7.0 的 `pkg/engine/headless` 存在但未被 import——补 import
   后 `go mod vendor` 自动带入。**无 Chrome/Chromium 时 Warn + 回退 standard
   爬虫**（LookPath 预检，不硬失败——生产机上没装浏览器不应炸任务）。
3. **cookie 预检（auth_invalid 事件）**：扫描创建时若带 auth 材料，异步对首个
   域名目标做一次带凭据 GET；401/403 → `auth_invalid` 扫描事件 + Warn。
   过期 cookie 是认证扫描最常见的静默失败——此前扫描"绿色完成"但结果悄悄
   空。fire-and-forget，绝不阻塞创建。

### B. traffic_capture 进流水线

1. **语义**：`traffic_capture` 阶段 = **"驱动流量过 MITM 并收割"**。executor
   复用 katana SDK 作为流量驱动器（`q.Proxy` 指向捕获窗口），MITM 侧
   OnResponse 收割 (method,url,status,ctype)。两路产出：
   - 爬虫链接视图（CrawlResult）+ MITM 交换视图（CapturedRequest）都落
     **crawl_records stage output**——下游 api_extract 拿到比裸爬虫丰富得多的
     记录集（真实请求/响应对，含 XHR/重定向后的最终 URL）；
   - reduce 双视图分治：CapturedRequest → **Endpoint finding
     （traffic_capture/authoritative）** + URL + webapp 边；CrawlResult →
     纯 URL finding（链接是候选不是实证）。
2. **per-job 会话而非池化**：收集回调是 executor run 的局部状态，跨 job 不可
   共享——池化没有意义。每 job 开一个 ephemeral loopback proxify 实例
   （`capture.Driver.Session`），信号量限并发（默认 8），Close 在 job 结束
   释放槽位。CA 与全局后台 capture 服务共享同一信任锚（`<data>/capture-ca`，
   `certs.LoadCerts` 进程全局幂等）。
3. **上游链经 guard 代理**：捕获窗口的 upstream = 该 job 的 guard 代理 URL
   （guard → 平台代理）——**MITM 转发的每一跳仍受 scope/egress 强制**
   （ADR 0011 不变量保持）。
4. **上游 bug 修复（fork 第三补丁）**：martian 的 `SetRoundTripper` 会用
   `ProxyURL(p.proxyURL)`（nil=直连）**覆写** proxify 传进来的 upstream
   transport 的 Proxy 闭包——proxify v0.0.16 的 HTTP 监听上游链从未生效过。
   fork 在 `setupHTTPProxy` 改走 martian 自己的 `SetDownstreamProxy` 缝隙
   （同时接通 transport Proxy 与 CONNECT 拨号，MITM 请求与 passthrough 隧道
   都链接）。配套补丁：`Run()` 的 `gologger.Fatal`（监听失败=杀进程）改为
   返回 error——per-job 会话不能有杀宿主进程的路径。
5. **默认关闭的门**：`policy.CaptureOptions{enabled}`，三层启用路径：
   - 新模板 `traffic_api` 的 capture 阶段带 `Options: {"enabled": true}`
     （StageTemplate.Options 与能力快照 merge 的既有机制）；
   - `full_recon` 增加 optional capture 阶段，**无 Options = 惰性**
     （executor 开局 return nil：无代理、无爬取、无 finding——默认行为不变，
     用户经扫描 override `capability.capture.enabled=true` 开启）；
   - 自定义 pipeline（ADR 0010）引用 traffic_capture 时自行配置。
6. **模板**：`traffic_api` = http → capture → api（SPA/重定向重灾区的端点
   收割链）；`full_recon` 的 api 阶段追加 capture 为第二输入源（与 crawl
   并列）。

## 后果

- 认证站点的 API 文档/GraphQL 变为可达（A1）；SPA 路由可爬（A2，需装
  Chrome）；cookie 过期从静默失败变为显式事件（A4）。
- traffic_capture 从"只有后台代理"升级为可编排阶段；api_extract 的输入质量
  显著提高（MITM 视角含真实交换）。
- fork 的 proxify 补丁增至三处（logger 竞态、Run Fatal、上游链）——上游修复
  跟踪 TODO。
- full_recon 默认行为完全不变（惰性阶段只多一行 stage 记录）。
- 代价：每启用 capture 的 job 多一个 loopback listener（信号量上限 8）；
  katana headless 需要 Chrome 存在（默认关）。

## 修订记录

- 2026-09-29：初版（v0.2.1，批次 A/B）。
