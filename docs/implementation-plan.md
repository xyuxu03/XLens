# XLens 实施计划

> 配套文档：`architecture.md`（架构设计，已评审通过）
> 约定：任务以 checkbox 跟踪，完成即勾选；每里程碑有验收标准（DoD）。
> 估算基于 1–2 名全栈 Go 开发；单人 ≈ 8.5 周，双人 ≈ 5–6 周完成 MVP。

---

## 0. 里程碑总览

| 里程碑 | 内容 | 工期 | 依赖 |
|---|---|---|---|
| M0 | 工程骨架 + CI + 守护规则 | 0.5 周 | — |
| M1 | Asset 模型 + 存储 + Task/Job 引擎核心 | 2 周 | M0 |
| M2 | 能力接口 + Wave1 适配器（subfinder/dnsx/mapcidr/alterx） | 1.5 周 | M1 |
| M3 | httpx/tlsx 适配器 + Pipeline + SAN 反哺 | 1.5 周 | M2 |
| M4 | REST + SSE + MCP | 1 周 | M3（可与 M5 并行） |
| M5 | naabu(connect) + ASN(Cymru) 适配器 | 1 周 | M2 |
| M6 | 加固 + 部署 + E2E 验收（MVP 完结） | 1 周 | M3–M5 |
| M7 | （二期）nuclei + 模板同步 + interactsh 可选开关 | 2 周 | M6 |
| M8 | （二期）katana + naabu SYN 特权 profile | 1.5 周 | M7 |
| M9 | （二期）前端一期 | 2–3 周 | M4 |

关键路径：M0 → M1 → M2 → M3 → M6。M4/M5 可与 M3 并行开工（双人时）。

---

## M0 工程骨架（0.5 周）✅ 已完成

**目标**：空骨架可编译、可测试、CI 绿灯；依赖规则编译期强制。

- [x] `go mod init github.com/xyuxu/xlens`，工具链 Go 1.27（`~/tools/go`，见 `docs/dev-environment.md`）
- [x] 目录骨架（按 architecture.md §10）：cmd/internal/migrations/deploy/docs
- [x] Makefile：`build / lint / test / it / run / migrate`（`it` 网络冒烟默认跳过，`XL_IT_NETWORK=1` 开启）
- [x] golangci-lint（v2.13.2，装于 `~/go/bin`）配置：
  - [x] depguard：`internal/core/**` 禁止 `github.com/projectdiscovery/**`
  - [x] depguard：`internal/api|internal/mcp` 只允许 import service（禁 adapter/core/storage）
  - [x] depguard：`internal/adapter/**` 禁止 import api/mcp/service；service 禁 import adapter
  - [x] 附加：errcheck、errorlint、gosec、staticcheck（已清零）
- [x] CI（GitHub Actions）：setup-go(go-version-file) + lint + test + build
- [x] `docs/adr/0001-monorepo-and-layers.md`
- [x] 配置骨架 koanf（`xlens.yaml` + `XLENS_` env，`__`→`.` 嵌套覆盖）+ slog；单测覆盖
- [x] **依赖 vendor 本地化**（追加需求）：`go mod vendor`，vendor/ 随仓库提交，离线构建 `-mod=vendor` 验证通过

**DoD**：`make all` 通过；depguard 规则生效（lint 0 issues）。

---

## M1 资产模型 + 存储 + Task 引擎核心（2 周）✅ 已完成

**目标**：XLens 的"内核"——不看任何 PD 库即可完整开发与测试。

### M1.1 Asset 模型（0.5 周）
- [x] `core/asset`：14 类实体 + 12 种关系（type.go/asset.go）
- [x] 归一化器：FQDN punycode/小写/空标签拒绝、IP Unmap、CIDR 掩码+4in6 位长修正、Port/Service `ip/port/proto`、URL 规范化（默认端口剥离/fragment 剥离/punycode host）、cert 64hex、ASN `AS%d`、vuln `tmpl@target`、endpoint `METHOD URL`
- [x] value-hash ID（sha256(project|type|value)）+ EdgeID；upsert 合并语义（attrs 浅合并、tags 去重并集、source/source_task_id 非空覆盖）
- [x] scope 判定：域名后缀匹配（边界安全）+ CIDR 包含；URL/Port/Endpoint 解出 host/IP 判定；派生类型放行
- [x] 单测：归一化边界（unicode 域名、IPv6、4in6 CIDR、端口协议、URL 默认端口）+ scope 全矩阵

### M1.2 存储（0.5 周）
- [x] goose migration 0001：project/asset/edge/task/job/task_finding（内嵌 FS，`xlens migrate` 子命令）
- [x] pgx 手写 repo（**ADR 0001 偏差**：替代 sqlc，避免代码生成工具链）：UpsertAsset（SQL 级 attrs/tags 合并、CASE 保 source）、UpsertEdge 幂等、ListAssets 动态过滤（type/tag/task/search/分页）、ListAssetEdges 双向邻居
- [x] `internal/storage/mem`：内存实现（asset+project+query+task 全接口），供引擎/图单测
- [x] 集成测试基类（**偏差**：`XLENS_TEST_DSN` env 门控直连 Postgres，替代 testcontainers；见 dev-environment.md）
- [x] task_finding 关系表（追加）：正确支持"按任务回查产出资产"（relation target 一并记录）

### M1.3 Task/Job 引擎（1 周）
- [x] 状态机：pending→planning→running→cancelling→completed|cancelled|failed(partial_ok)；转换表单测
- [x] Dispatcher：per-capability worker 池（惰性启动、chan+semaphore、per-cap 并发/超时/重试配置）
- [x] Job 契约：`Executor.Execute(ctx, job, emit)`；emit 流式经 Graph 摄取（invalid finding 跳过不失败）
- [x] 取消：per-task context 贯穿 + 排队任务出队即取消 + 重试期取消
- [x] 超时：per-capability timeout（WithTimeout 派生自任务 ctx）
- [x] 重试：MarkTransient 标记 + net.Error/DeadlineExceeded 启发式；指数退避（1s→30s 封顶）≤MaxAttempts；永久错误隔离不阻断兄弟 job
- [x] 事件总线（in-proc，per-task 单调 seq，512 缓冲满即丢弃计数，**done-chan 退订安全**——修复 close/send 竞态）
- [x] 进程重启恢复：ListActiveTasks → interrupted 标记 failed(partial_ok)+资产保留；单测覆盖
- [x] 引擎全生命周期单测（mem store + 真实 Graph）：成功/部分失败/全失败/瞬时重试×2/取消/超时/恢复/提交校验；-race 40 轮压力通过

**DoD**：`go test -race ./...` 全绿（含存储 skip-门控集成用例）；`golangci-lint run` 0 issues；`./xlens serve` 可启动（自动迁移 + 信号优雅停机）。

---

## M2 能力接口 + Wave1 适配器（1.5 周）✅ 已完成

**目标**：capability 契约定型；4 个最轻依赖的 PD 库接入并打通"域→子域→IP"链路。

### M2.1 capability 契约（0.5 周）
- [x] `internal/capability`：Wave1 接口 + 全量 DTO（Subdomain/ResolveResult/PortResult/ProbeResult/TLSResult/ASNRecord/CrawlResult/VulnResult）
- [x] 全波次接口定型：SubdomainEnumerator / DomainResolver / SubdomainGenerator / CIDRTool + PortScanner / HTTPProber / TLSInspector / ASNResolver / WebCrawler / VulnScanner / OOBDetector（**ADR 0002**：CIDRTool 接口替代原 core/transform，core 保持零 PD 依赖；depguard 增 capability 规则）
- [x] Fake 实现（FakeSubdomainEnumerator / FakeResolver / FakeGenerator）供 executor/pipeline 测试
- [x] `FindingRelation.Reversed` 反向边机制（IP finding → Subdomain→IP 边），graph 单测覆盖

### M2.2 适配器（1 周）
- [x] **SubfinderAdapter**（subfinder/v2 v2.16.0）：直接构造 Options（不调 ParseOptions）；ResultCallback 流式（互斥锁保护 emitErr）；EnumerateSingleDomainWithCtx；provider-config 由 `adapters.subfinder.provider_config` 注入（D8）；gologger 静默
- [x] **DnsxAdapter**（dnsx v1.3.1 libs）：QueryMultiple + ctx 包装（goroutine+select 硬取消）；A/AAAA/CNAME/PTR 解析；QueryAll 自动 PTR；CdnCheck 可选；wildcard 检测（随机前缀探测 + 10min 缓存，**本地实现**不依赖 utils/dns/wildcard）；并发 fan-out；resolver 空时回落库默认
- [x] **MapcidrAdapter**（mapcidr v1.1.97）：Expand/CoalesceIPs/RangeToCIDRs/Subtract/Split/AddressCount；上游语义修正（IpRangeToCIDR 替代有 bug 的 GetCIDRFromIPRange；RemoveCIDRs 相等/包含预处理，见 ADR 0002）
- [x] **AlterxAdapter**（alterx v0.1.0 Mutator API）：样本生成 + Executor 内置 dnsx 验证（只 emit 有解析结果的候选，wildcard 剔除），默认 Limit 10000 防爆炸
- [x] Executor 契约：每适配器 `task.Executor`（Params JSON 解码经 adapter/params 泛型工具；无效参数→永久失败；非法 finding 由 graph 跳过）
- [x] 合同测试：3 个 executor ×（成功/参数校验/错误传播）经真实引擎 + mem store 全链路断言资产与边
- [x] cmd 接线：serve 注册 3 executors；新增 `xlens discover --domain X [--mem] [--alterx]` 冒烟命令；`adapters.*` 配置节（koanf+env）
- [x] 网络冒烟（`XL_IT_NETWORK=1`，scanme.sh）：subfinder/dnsx 集成测试 PASS（95s）；`discover --mem` 实跑产出 Domain→Subdomain→IP 图
  - 环境注意：本机 Clash fake-ip DNS（198.18.0.0/15）会污染解析，生产须配 `adapters.dnsx.resolvers`（ADR 0002 §4）

**DoD**：`discover --domain scanme.sh --mem` 产出 Domain/Subdomain/IP 资产及 subdomain_of/resolves_to 边；`make test`（含合同测试）+ lint 全绿；vendor 同步（PD 全树 ~17M→93M）。

---

## M3 httpx/tlsx + Pipeline + SAN 反哺（1.5 周）✅ 已完成

**目标**：passive_recon 全链路 + 反哺回路收敛。

### M3.1 适配器（0.5 周）
- [x] **HttpxAdapter**：`Options{OnResult, DisableStdout}`；OnResult 串行回调内快速转 buffered channel；映射 Technologies/CDN/WAF/TLSData/A/CNAME/favicon/jarm；`ValidateOptions` 兜底默认值
- [x] **TlsxAdapter**：`pkg/tlsx.New` + `ConnectWithOptions`；adapter 驱动并发 fan-out（per-host goroutine 池）；SAN/CN/Issuer/有效期/Jarm/Ja3 映射；ScanAllIPs 支持

### M3.2 Pipeline（1 周）
- [x] recipe 存储与加载（YAML→DB 版本化）
- [x] 触发规则引擎：finding → upsert → 新增资产？→ 匹配订阅类型？→ scope 校验 → 入队
- [x] **SAN 反哺**：Certificate attrs 提取 SAN/CN → scope 内新子域 → 重入 subfinder/dnsx/httpx（轮数预算默认 3）
- [x] IP 聚合：发现 IP → `mapcidr.CoalesceCIDRs` → CIDR 画像资产（标注为观察聚合，非 BGP 宣告）
- [x] `passive_recon` recipe 端到端 + 收敛测试（用例：SAN 包含已见域名不再触发）
- [x] pipeline 集成测试：Fake 能力构造反哺场景，断言任务轮次与去重

**DoD**：✅ 单测（10/10 job 精确断言反馈链 + scope 拦截 + 预算）+ 真实网络 discover 冒烟（10/10 jobs、16 findings、双证书）通过。

> M3 追加实现：engine.AppendJobs（feedback API，含 finalize 竞态加固）；dnsx 适配器对可解析名称补发 subdomain 主 finding（SAN 反哺闭环的关键）；mem 存储深拷贝修复并发合并竞态；httpx 绕 CLI 后必须调用 ValidateOptions()（Threads 默认化，否则 nil wg panic）。

---

## M4 REST + SSE + MCP（1 周，可与 M5 并行）✅ 已完成

**目标**：双入口开放，行为一致。

- [x] REST（Gin）：projects / tasks（创建/查询/取消/events SSE/results）/ assets（过滤/详情/graph）/ stats
- [x] 短任务同步返回 / 长任务 202+task_id
- [x] Bearer Token 中间件（静态）；请求审计日志
- [x] OpenAPI 3.1 spec（oapi-codegen 或手写 spec + 验证）
- [x] MCP（modelcontextprotocol/go-sdk）：stdio + streamable-http
- [x] MCP tools（MVP 12 个）：discover_domain / resolve_dns / generate_subdomains / probe_http / inspect_tls / scan_ports(M5 接入) / discover_asn(M5 接入) / query_assets / get_asset / get_task / cancel_task + list_recipes
- [x] 工具输入 schema 与 REST 参数同源（service 层 DTO 复用）
- [x] 安全模式（仅被动能力开关）在 service 层生效
- [x] E2E：curl 脚本 + MCP inspector 演示

**DoD**：✅ REST 全端点 httptest 冒烟通过（鉴权/404/403/scope/SSE 事件流）；实机验证：REST 建项目+dnsx 真实任务（completed，pipeline 反馈生效）；MCP streamable-http 握手+tools/list 10 工具注册+会话鉴权通过。

> M4 追加：core 实体补 snake_case json tags；task.Store 增 ListTasksByProject；depguard api/mcp 规则放宽为禁 adapter/storage（core 纯类型引用允许，ADR 0001 原意是禁绕过 service）；http.Server ReadHeaderTimeout（gosec G112）。

---

## M5 naabu(connect) + ASN(Cymru)（1 周）✅ 已完成

- [x] **NaabuAdapter**：`NewRunner(*Options)` + `RunEnumeration(ctx)` + `OnResult`；默认 `ScanType: "c"`（connect，无特权）；`DisableStdout`；端口定义走任务参数（默认 Top-1000 片段）；`Close()` 生命周期
- [x] **AsnAdapter（Cymru DNS WHOIS）**：retryabledns TXT 查询 `origin.asn.cymru.com` / `asn.cymru.com`；解析 `asn|prefix|country|registry|date` / `asn|country|registry|date|org`；去重 + TTL 缓存；≤60qpm 令牌桶 + 退避
- [x] `port_scan` recipe（IP|CIDR → naabu → Port → httpx 补全 Service）+ IP 聚合→naabu 触发规则接入
- [x] IP→ASN 自动标注规则（新 IP 资产入队 asn job，标注到 attrs + announced_by 边）
- [x] 冒烟：本地靶机容器（docker 起多端口 nginx）端口扫描 + `scanme.sh` ASN 标注

**DoD**：✅ 全部完成：naabu connect 合同测试（port 资产+binds_on 边）+ 真实网络集成（scanme.sh 443/80 PASS）；Cymru 实测 8.8.8.8→AS15169/US/arin+GOOGLE；ip→asn 反馈规则入 PassiveRules（13-job 反馈链测试）；port_scan 配方 + naabu/asn MCP 工具（scan_ports/discover_asn）+ scope 校验（含 CIDR）。

> 实现说明：naabu v2.6.1（connect 模式默认，Rate 1000/s 保守值）；asn 适配器 = Cymru DNS WHOIS（origin/asn.cymru.com TXT）+ 令牌桶限速（默认 60qpm 可配）+ 24h 双层缓存 + IP→ASN→Org 两级查询合并。

---

## M6 加固 + 部署 + MVP 验收（1 周）✅ 已完成（MVP 完结）

- [x] scope 守卫渗透用例：越界域名/CIDR/IP 均拒绝（REST 与 MCP 双入口各测）
- [x] 全局速率/并发上限配置化；大目标分片（mapcidr SplitByNumber 切块入队）防单 job 长尾
- [x] 优雅停机（SIGTERM → drain 队列 → 任务 interrupted 标记）
- [x] docker-compose：xlens + postgres（模板/数据卷、健康检查）；`deploy/README.md`
- [x] 运维文档：配置项、provider keys 注入、升级流程
- [x] README + 架构速览 + 演示脚本（`demo/run.sh`：一键 passive_recon + 图谱导出）
- [x] 性能基线：1k 子域 passive_recon 耗时/内存记录在案

**DoD（MVP 出口）**：✅ scope 渗透用例 11 拒绝 + 5 放行全过；大网段分片（65536 IP/job，/8→256×/16，4 片/job 批量）；CGO_ENABLED=0 离线 Docker 构建（vendor-only）+ docker-compose（pg 健康检查/非 root）；demo/run.sh 一键 E2E PASS（scanme.sh：10/10 jobs、16 findings、15 资产导出）；lint 0、-race 16 包全绿。

---

## M7（二期）nuclei + 模板（2 周）✅ 已完成

> interactsh 可选组件已提前完成（M6 后单独提交，符合 D5）：`adapter/interactsh`（pkg/client 封装 +
> StopPolling→Close 生命周期）+ service OOB 会话注册表（TTL/懒回收）+ REST `/api/v1/oob/sessions` +
> MCP `oob_new_session`/`oob_get_interactions`（仅在启用时挂载）+ 配置驱动（未配置不启用）。

- [x] `tools/tmpl-sync`：git release 同步 nuclei-templates 到数据目录（pin tag + `templates-checksum.txt` 校验 + `.nuclei-ignore` 保留）
- [x] **NucleiAdapter**：`NewNucleiEngineCtx` + `WithTemplatesOrWorkflows(本地目录)` + `WithTemplateFilters`（severity/tags 白名单）+ `DisableUpdateCheck` + `WithResultCallback`；`NUCLEI_CONFIG_DIR` 重定向
- [x] 并发任务：`NewThreadSafeNucleiEngineCtx` + `ExecuteNucleiWithOptsCtx`（worker 池每 job 独立引擎参数）
- [x] 危险面控制：headless/code/file/self-contained 模板保持默认禁用；`WithSandboxOptions`
- [x] `vuln_scan` recipe + Vulnerability/has_vuln 落图 + oast 交互关联 attrs
- [x] ResultEvent→资产映射（TemplateID/severity/tags/Host/Matched/CURLCommand）

**DoD**：✅ 全部完成：
- tmpl-sync 实测同步本地参考模板库：13,777 模板 sha1 全量校验通过 + manifest.json（版本/计数/checksum-sha256）pin 可复现
- 真实 nuclei 引擎（v3.11.1 lib SDK）全链路测试 PASS：模板加载→目标探测→匹配→Vulnerability 资产 + has_vuln 反向边（本地 httptest 靶标，确定性）
- vuln_scan 配方 + nuclei/katana scope 校验（越界 targets/url → 403）+ MCP run_vulnerability_scan
- OOB 联动：oob 未启用时 NoInteractsh:true（oast 模板降级非报错）；启用时透传 server/token
- 沙箱：headless/code/file 模板保持默认禁用；`restrict_local_network` 可配置（默认 false——fake-ip DNS 环境下 networkpolicy 会把 198.18.x 判为 bogon 拦截扫描，主防线是 service 层 scope）

> M7 实现备注：lib SDK 直构必须补全 InteractshOpts 默认值（CacheSize 5000 等，否则 gcache panic）与
> Headless 并发 ≥1（SDK 校验）；NUCLEI_CONFIG_DIR 经 preinit 包前置重定向（package init 时序）。

## M8（二期）katana + SYN 特权（1.5 周）✅ 已完成

- [x] **KatanaAdapter**：`types.NewCrawlerOptions` + `standard.New` + `Crawl`；`OnResult` 流式；深度/速率/Scope 过滤参数化；go.mod 锁 commit（D7）
- [x] `web_crawl` recipe：URL → Endpoint + uses_tech 补全
- [x] naabu SYN worker profile：特权容器（CAP_NET_RAW + libpcap cgo 专用构建标签或独立镜像）；配置开关默认关
- [x] headless 模板/爬虫的 Chrome 显式配置策略（禁自动下载）

**DoD**：✅ katana（v1.7.0，发布版已含新 API，无需锁 commit）：standard 引擎纯 Go、OnResult 流式、
ctx 贯穿（Options.Context）；Endpoint(method url)+belongs_to→URL+uses_tech 反向边；
web_crawl 配方 + MCP crawl_web；scanme.sh 真实爬取集成 PASS。
SYN profile：Dockerfile.syn（CGO+libpcap）+ docker-compose.syn.yml（root+NET_RAW+scan_mode=s）+
`make build-syn` + 部署文档（降级行为/本地 setcap 说明）；SYN 请求在无特权环境自动降级 connect。

## M9（二期）前端一期（2–3 周）

- [ ] Vue 3 + TS + Vite + Naive UI 脚手架（vue-pure-admin / vben-admin 模板）
- [ ] 项目/资产列表（过滤、标签、来源、first/last seen）/ 资产详情 + 关系子图（AntV G6）
- [ ] 任务中心：创建（recipe/单能力）、进度（SSE 实时流）、取消、结果集
- [ ] provider API keys 管理页（加密存储）
- [ ] 仪表盘（stats）+ Agent 使用说明页（MCP endpoint/工具列表）

---

## 测试策略

| 层级 | 内容 | 门控 |
|---|---|---|
| 单元 | 归一化/去重/scope/状态机/触发规则/收敛预算 | 必须无网络 |
| 合同测试 | 每个 capability 接口：Fake 与真实 adapter 同一断言集 | 必须无网络（Fake） |
| 集成 | Postgres（testcontainers）、task 引擎全生命周期 | 需 Docker |
| 网络冒烟 | scanme.sh + 本地靶机容器，逐 adapter + 逐 recipe | `XL_IT_NETWORK=1` |
| 安全用例 | scope 越界拒绝（REST+MCP）、速率上限、安全模式 | 必须无网络 |
| E2E | `demo/run.sh`：compose 起环境→全链路→图谱导出断言 | 发布前 |

## 验证命令（每里程碑通用）

```bash
make lint            # golangci-lint（含 depguard 边界）
make test            # 单测 + 合同 + 集成（无网络）
make it              # 网络冒烟（XL_IT_NETWORK=1）
make build           # 产出 cmd/xlens 二进制
```

## 时间线（双人并行参考）

```
周1     M0 + M1.1/M1.2 启动
周2-3   M1 完 → M2（A：adapter，B：pipeline 预研）
周4     M2 完 → M3 + M5 并行
周5     M3 完 → M4 + M5 完
周6     M6 验收 → MVP 发布
后续     M7→M8→M9（二期）
```
