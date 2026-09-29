# ADR 0012: Phase 2 能力包——traffic_capture（proxify 内嵌）与 massdns 可选加速器

日期: 2026-09-29
状态: 已接受

## 背景

ADR 0006 在能力注册表为 Phase 2 预留了两个能力名（`traffic_capture` /
`subdomain_bruteforce` 的加速器），architecture §17 冻结了产品定位：

- **traffic_capture**：MITM 流量捕获，作为 Endpoint/API 提取的**最高置信度来源**
  （真实业务流量里出现过的 `METHOD URL` 一定是活端点），同时可作为项目级
  上游出口代理——扫描流量（爬取/探测）流经捕获代理时自动留痕。
- **subdomain_bruteforce 加速**：原生路径（alterx 生成 → dnsx 解析 → 泛解析过滤）
  保持单二进制；massdns 仅作**配置门控的可选加速器**（外部二进制）。

两个能力都不进默认路径：capture 默认关闭，massdns 默认不配路径。

## 决策

### A. traffic_capture——内嵌 proxify 的全局捕获代理

1. **形态**：`internal/adapter/capture` 内嵌 PD proxify（martian MITM 引擎），
   `xlens web` 同进程内多起一个 HTTP 正向代理监听（默认 `127.0.0.1:8888`，
   仅 loopback）。不开 SOCKS5、不落请求/响应 dump 文件、不上游链。
2. **配置门**（`proxy:` 段）：
   - `capture_enabled: false`（默认）；
   - `capture_listen: "127.0.0.1:8888"`；
   - `capture_project: ""` —— 启用时的**归因项目**（id 或公开 seq，必填）。
     启用而未配置项目 = 启动失败（显式错误）；项目不存在 = 启动失败
     （操作者先建项目再开捕获，fail-fast 而非静默丢弃）。
   - 非 loopback 监听地址允许但打 Warn（代理本身无认证，暴露到网络面
     等于开放无鉴权出口，由操作者自己承担）。
3. **CA**：`certs.LoadCerts(<data>/capture-ca)` 首次自动生成（Proxify CA，
   私钥 0600 落盘），跨启动复用；过期/损坏时报错要求重装。CA 证书经
   `GET /api/v1/capture/ca`（Bearer 鉴权）下载安装到浏览器后 HTTPS 才可
   MITM；未安装时 HTTPS 连接会证书报错（HTTP 流量不受影响）。
4. **捕获 → 资产**：`OnResponse` 回调（带完整请求上下文）取
   `(method, url, status, content-type)`，经 Ingester 落三类资产：
   - **Endpoint 行**：`Source=traffic_capture`、`Confidence=authoritative`
     （真实流量出现过的端点不需要再"候选"），走既有 `UpsertEndpoint`
     （first_seen/last_seen 语义）；
   - **URL 资产** + `belongs_to` WebApp 边（同 reduce.HTTP 的形态，
     `source_scan_id=''`——捕获不属于任何扫描）；
   - **不做 observation**：observation.scan_id 有 FK 且语义是"扫描时间线"；
     捕获是持续性后台流，端点行的 first/last_seen 已承载时序。资产图的
     新增可见性由既有资产页承担。
5. **范围语义**：项目 scope 非空时**丢弃**范围外命中（debug 日志 + 计数）——
   scope 定义项目边界，操作者浏览范围外站点不应混入项目资产。scope 为空
   （无限制项目）时全量接收。
6. **去抖**：`(method, url)` 30 秒窗口内重复命中合并（浏览会话对同一端点
   反复打），避免内嵌 SQLite 写放大；窗口外或状态码变化才再次落库。
7. **链式捕获**（与 ADR 0008/0011 组合）：项目 `egress_policy.use_proxy`
   且平台 `proxy.url` 指向 capture 监听地址时，扫描流量本身经捕获代理——
   爬取发现的每个端点自动进端点表，MITM 视角与爬虫视角互相印证。
   v0.2.0 单一归因项目（全流共用 `capture_project`）。
8. **进程安全**：proxify 的 `Run()` 在监听失败时走 `gologger.Fatal`（= 进程
   退出）——capture 在启动前**预检端口可绑**（bind+close）把失败面收敛到
   配置错误；残余竞态窗口（预检与实际监听之间）在代码注释中声明。gologger
   全局静音（与 alterx 相同的 `silenceOnce` 手法）。
9. **分层**：契约（`capability.CaptureRuntime`：Status/CAPEM）放
   `internal/capability`（PD-free）；proxify 只在 `internal/adapter/capture`；
   `internal/service` 持薄包装（nil-safe）；api 只读两个端点
   （`GET /capture/config`、`GET /capture/ca`）。MCP 不暴露（操作者驱动，
   非 agent 驱动）。

### B. subdomain_bruteforce——massdns 可选加速器

1. **定位**：**resolve 阶段的批量加速器**，不是独立能力。原生路径
   （alterx → dnsx 逐名解析）完全保留且为默认。
2. **门控**：`adapters.brute.massdns_path`（默认 `""` = 关）。配置了路径
   且解析批量 ≥ 阈值（200 名）时，resolve 阶段把整个批量交给 massdns
   （`--root`、`-t A`、`-o Sn`、stdin 域名表、临时 resolvers 文件复用
   `adapters.dnsx.resolvers`），解析 `-o Sn` 的 ANSWER 行
   （`domain TTL IN A ip`）。policy 里的 `bruteforce.use_massdns` 字段
   保持 schema 占位（合并逻辑已有），v0.2.0 以平台路径配置为唯一门。
3. **命中后补全**：massdns 只给 A 记录；CNAME/CDN/泛解析判定仍走 dnsx
   对**命中集**（≪ 候选集）逐一补查——泛解析过滤是不可跳过的正确性闸门。
4. **失败回退**：二进制缺失/执行失败/输出解析失败 → Warn 日志 + 回退
   dnsx 原生路径（可用性优先于速度）。
5. **root 运行**：massdns 默认 drop 到 nobody；xlens 以 root 运行时显式
   传 `--root`（否则拒绝执行）。此为生产环境现实妥协，注释声明。
6. **单二进制形态不受影响**：默认配置无外部依赖；massdns 是显式 opt-in
   的性能件，不配不装不影响任何现有行为（ADR 0006 的约束保持）。

## 后果

- Endpoint 表获得 `traffic_capture` 来源的 authoritative 端点，与
  api_extract（candidate）/crawl（弱）形成置信度分层。
- 捕获代理是**持续性**后台组件：无生命周期管理（启停=改配置重启进程）；
  v0.2.0 无运行时开关 API——刻意保持简单。
- CA 私钥落在数据目录是明确的信任锚（0600）；文档必须提示备份与泄漏风险。
- massdns 引入外部二进制依赖面（仅 opt-in），测试用假二进制脚本驱动。
- 两者都不改变现有 policy schema 与 REST 兼容性（`capture/config` 为新增
  只读端点）。

## 修订记录

- 2026-09-29：初版（v0.2.0，Phase 2）。
