# XLens

面向 AI Agent 的 **Scanner Platform + Asset Intelligence Platform**。ProjectDiscovery 只是底层扫描引擎；XLens 提供批量扫描、策略控制、持久化任务队列、观测时间线与 REST/MCP 双入口。

```
Domain → Subdomain → IP → Port → Service → URL → Technology/Certificate/CDN/ASN
                 ▲                    │
                 └── TLS SAN 反哺 ←──┘
```

> **状态**：单二进制（内嵌 SQLite + Vue），web 单模式入口，首启注册即 system_admin。`make all` 全绿，CI 覆盖前后端，E2E 通过。nuclei 模板为外部目录（`adapters.nuclei.template_dirs` 或默认 `<data>/nuclei-templates/`）。

## 入口

- **启动**：`./xlens` 裸跑即 Web 控制台（REST + MCP 同端口；等价 `./xlens web`，支持 `./xlens --data-dir <dir>` 等 flag 直跑）。辅助子命令：`xlens mcp`（stdio）、`xlens migrate`、`xlens backup`（在线一致性备份）、`xlens restore`（停机暂存恢复）、`xlens version`。`/health` 为存活探针，`/health/ready` 与 `/api/v1/health` 检查真实 DB/查询就绪状态。**首次部署**：打开控制台注册第一个管理员账号（`system_admin` 存在后注册接口自动关闭）；账号管理在控制台「设置」页进行。
- **REST**：`GET /api/v1/...`（projects 含 scope/egress PATCH 与 `DELETE /projects/:id` 级联删除、targets/parse、policies、pipelines、capabilities、scans 全生命周期 + summary/targets/results?type= + report?format= + events?since= 增量轮询 + `DELETE /scans/:id`（仅终态可删，资产保留）、assets/urls/endpoints/apis/profiles），Bearer 鉴权；auth（login/register/refreshToken/setup-status）+ users 管理（system_admin）；扫描与项目 ID 支持纯数字公开序号（如 `/api/v1/scans/1`）与完整 id 双寻址；viewer 角度 secret 资产值与原始匹配上下文自动脱敏（agent/admin 明文）；**审计日志**（`GET /audit-logs`，system_admin 专属）——登录成败、注册、用户/Token 管理、scope/egress 变更、删除操作、渠道 CRUD 全留痕（REST 与 MCP 工具调用同源归因：控制台用户 / `mcp:<name>` / local），fire-and-forget 写入不影响业务，保留期随 `events.retention_days`；前端"设置 → 审计日志"可过滤查询
- **AI**：AI 服务（多 Provider）贯穿控制台与 MCP——对话编排（`/ai/chat`）、资产画像（`/ai/runs`）、侦察建议审批流（`/ai/assist/runs` + actions approve/reject）、**JS→API 接口发现**（`/ai/js/analyze` 调用方供 JS；`/ai/js/target` 单目标模式，服务端自动抓取同源 JS）；扫描完成后自动对 JS 做 API 富集（post-scan enrichment）。AI 推断的接口一律写 `ai_endpoint_candidate` 候选表（`source=agent`，带 confidence/evidence/model/prompt_version），**规则解析器复现后才提升为正式 endpoint 资产**——AI 幻觉永不污染已验证事实；前端资产详情抽屉（url/webapp）内嵌「AI API 发现」面板，AI 工作台页可查看全部 runs/insights/actions
- **MCP**：**`/mcp/core`** streamable-HTTP 是 AI 默认入口，仅 6 个任务工具（`recon_start` 目标即扫描、自动建/复用项目；`recon_wait/status/results` 等待与聚合结果；`asset_profile` 单目标画像；`recon_stop` 停止）——mode（quick/standard/deep）与 rate（slow/normal/fast）解耦，agent 无需理解项目、Pipeline 或调度；**`/mcp`** 保留完整高级工具（项目/扫描/资产图谱/端点/情报）及 `capability_run` 原子能力调用（subdomain/resolve/port/web/tls/crawl/nuclei），`xlens mcp` 提供 stdio；同端口、同一 Bearer（控制台签发的 MCP token 或控制台 JWT），列表输出为分页信封 + 紧凑值（verbose=true 取全字段）
- **情报层**：http_probe 存关键响应头（Server/WWW-Authenticate/Location/X-Powered-By 等）到 webapp/url 资产；endpoint 带 `auth_required`（401/403 推导）+ host/path/status/param 结构化过滤；发现链输出经聚合层变成"带建议动作的排好序攻击面"，agent 直接进验证/利用
- **发现策略**：`POST /api/v1/discoveries` + MCP `discover_assets`——目标 + 策略（subdomain/web/network/full/tls；vuln 显式主动检测）即完成资产发现。核心策略使用固定 Recipe：阶段按持久化 ordinal 顺序执行、阶段内并行、SAN 仅展开一次；不再让 crawl/API 越过未完成的 brute/resolve。旧自定义 Pipeline 暂时保留为高级兼容能力
- **多目标批次**：控制台一次提交多个目标即按目标拆成独立任务（`POST /api/v1/batches`，REST/MCP 同源），任一目标失败/停止不影响其他目标；任务列表按 `batch_id` 过滤
- **截图与备案富化**：扫描完成后自动为前 12 个站点截图（需系统安装 Chromium/Chrome），资产详情可手动截取或查看已有截图；ICP 备案查询走工信部官方接口（内置滑块识别、串行限流、WAF 熔断冷却、代理/IPv6 轮询、12h 缓存），网站/APP/小程序/快应用备案任务、批量导出；REST `GET /api/v1/icp?domain=`、MCP `lookup_icp`、控制台资产详情自动展示
- **可选 AI 暴露面分析**：`/ai` 控制台与 `/api/v1/ai/*` 使用内嵌 XNormal Agent Harness（github.com/xyuxu03/xnorma）+ OpenAI 兼容端点，对固定扫描产生的 Service/WebApp/URL/Certificate 证据做只读服务理解；结果独立保存为“AI 推断（未验证）”，不直接改资产事实。按证据哈希缓存，模型故障不影响扫描；无多 Agent、无 Bash、无独立 Harness 服务
- **Assist 有界补测**：`POST /api/v1/ai/assist/runs` 启动单 ChatModelAgent 调查，`/ai/actions/:id/approve|reject` 逐次审批。每轮仅一个结构化 Action、最多两轮，能力限 `subdomain|resolve|port|web|tls|crawl`，禁止 CIDR/range/ASN、自由 Override 和 Nuclei。审批经 SQLite Checkpoint 跨实例恢复；批准后才复用单能力 ScanService，扫描等待不调用模型，结果由 Reducer 写图。取消 AIRun 不会隐式取消已独立运行的扫描，停止 Action 才会请求取消关联扫描
- **采集引擎边界**：subfinder / dnsx / alterx / naabu / fingerprintx / httpx / tlsx / katana 负责信息收集，nuclei 用于显式 `vuln` 策略与 `full` 策略的可选 vuln 阶段（full = 信息收集 + 精选漏洞扫描，无活跃 Web 资产时自动跳过）；已移除独立的 proxify 流量捕获与 interactsh OOB 组件，避免偏离 Agent 自动化资产发现主流程。
- **认证扫描**：项目/扫描级 auth（headers/cookies）贯通 **http_probe / crawl / vuln_scan(nuclei) / api_extract** 四路（此前 api_extract 的 spec 探测不带 cookie，认证站点的 OpenAPI/GraphQL 文档静默 401）；`adapters.katana.headless` 开 JS 渲染爬取（默认关，缺浏览器自动回退）；扫描创建时 cookie 预检，401/403 → `auth_invalid` 扫描事件（过期会话不再静默）
- **bulkdns 批量解析加速**：≥200 名的解析批量默认经公共 DoH（Google/Cloudflare，HTTP/2 持久连接）并保留系统 resolver 回退；显式配置 `adapters.dnsx.resolvers` 时改用指定 resolver，命中集仍走 dnsx 补全 CNAME/CDN/泛解析过滤。纯 Go 实现，无外部二进制依赖
- 所有入口走同一 `planner→scheduler→queue→worker→exec→reduce→merger` 执行路径，无绕过

- **免费情报监控**：控制台「情报监控」页提供 GitHub 公开代码泄露搜索（`enrich.github.token`）与 NVD CVE 搜索（可选 `enrich.cve.api_key`），MCP `search_github_leaks` / `search_cve` 同源；监控任务按 Cron 周期执行，结果去重并保留运行历史（`/api/v1/intel/monitors`）；WPS 群 @机器人 可回调 `/api/v1/webhooks/wps/:channel_id`（渠道 UUID + robot_key 校验），由 AI 对话自动建项目并启动扫描

## 分层（depguard 编译期强制）

```
api / mcp → service → scanner core ← adapter(PD)
```

core/asset、capability 零 ProjectDiscovery 依赖；PD 类型不出 adapter 层。

## 开发

> 模块地图与运行时/交付索引：[docs/module-map.md](docs/module-map.md)。

```bash
make lint test build    # 全量校验
go mod tidy             # 改依赖后同步
```

- Go 工具链在 `~/tools/go`（不在默认 PATH，Makefile 已自带）；`GOPROXY=https://goproxy.cn,direct`
- CI：自托管 runner（GitHub 托管受 billing 限制）——`runs-on: self-hosted`，触发仅 push(main) + 手动派发（无 pull_request，fork PR 永不上机）；runner 内存受限（2C/1.9G），CI 走 `make ci XL_LINT=vet`（lint 用 go-vet 档，其余与本地一致）；完整 golangci-lint 本地 `make lint` 跑
- 集成测试用内嵌 SQLite 临时文件库，无外部依赖、无门控
- 配置：`config.yaml`（从 `config.example.yaml` 复制；兼容旧 `xlens.yaml` 自动回退）+ `XLENS_` 环境变量覆盖（`__` 映射嵌套）；可选 `http_auth` 为控制台和未认证请求增加 HTTP Basic Auth（REST/MCP Bearer 会话不变，公网须配合 HTTPS）
- 部署、在线备份、恢复与升级/回滚：[deploy/README.md](deploy/README.md)。同一数据目录仅允许一个 Web/stdio 控制面；首启配置和程序创建的 DB/备份使用 0600，既有敏感文件权限过宽时启动告警但不会自动 chmod。
