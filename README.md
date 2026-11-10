# XLens

面向 AI Agent 的 **Scanner Platform + Asset Intelligence Platform**。ProjectDiscovery 只是底层扫描引擎；XLens 提供批量扫描、策略控制、持久化任务队列、观测时间线与 REST/MCP 双入口。

```
Domain → Subdomain → IP → Port → Service → URL → Technology/Certificate/CDN/ASN
                 ▲                    │
                 └── TLS SAN 反哺 ←──┘
```

> **状态**：单二进制（内嵌 SQLite + Vue），web 单模式入口，首启注册即 system_admin。`make all` 全绿，CI 覆盖前后端，E2E 通过。nuclei 模板为外部目录（`adapters.nuclei.template_dirs` 或默认 `<data>/nuclei-templates/`）。

## 入口

- **启动**：`./xlens` 裸跑即 Web 控制台（REST + MCP 同端口；等价 `./xlens web`，支持 `./xlens --data-dir <dir>` 等 flag 直跑）。辅助子命令：`xlens mcp`（stdio）、`xlens user`（账号）、`xlens migrate`、`xlens version`
- **REST**：`GET /api/v1/...`（projects 含 scope/egress PATCH 与 `DELETE /projects/:id` 级联删除、targets/parse、policies、pipelines、capabilities、scans 全生命周期 + summary/targets/results?type= + report?format= + events?since= 增量轮询 + `DELETE /scans/:id`（仅终态可删，资产保留）、assets/urls/endpoints/apis/profiles），Bearer 鉴权；auth（login/register/refreshToken/setup-status）+ users 管理（system_admin）；扫描与项目 ID 支持纯数字公开序号（如 `/api/v1/scans/1`）与完整 id 双寻址；viewer 角度 secret 资产值与原始匹配上下文自动脱敏（agent/admin 明文）；**审计日志**（`GET /audit-logs`，system_admin 专属）——登录成败、注册、用户/Token 管理、scope/egress 变更、删除操作、渠道 CRUD 全留痕（REST 与 MCP 工具调用同源归因：控制台用户 / `mcp:<name>` / agent / local），fire-and-forget 写入不影响业务，保留期随 `events.retention_days`；前端"设置 → 审计日志"可过滤查询
- **MCP**：**`/mcp/core`** streamable-HTTP 是 AI 默认入口，仅 6 个任务工具（`recon_start` 目标即扫描、自动建/复用项目；`recon_wait/status/results` 等待与聚合结果；`asset_profile` 单目标画像；`recon_stop` 停止）——mode（quick/standard/deep）与 rate（slow/normal/fast）解耦，agent 无需理解项目、Pipeline 或调度；**`/mcp`** 保留完整高级工具（项目/扫描/资产图谱/端点/情报），`xlens mcp` 提供 stdio；同端口、同一 Bearer（静态 token 或控制台 JWT），列表输出为分页信封 + 紧凑值（verbose=true 取全字段）
- **情报层**：http_probe 存关键响应头（Server/WWW-Authenticate/Location/X-Powered-By 等）到 webapp/url 资产；endpoint 带 `auth_required`（401/403 推导）+ host/path/status/param 结构化过滤；发现链输出经聚合层变成"带建议动作的排好序攻击面"，agent 直接进验证/利用
- **发现策略**：`POST /api/v1/discoveries` + MCP `discover_assets`——目标 + 策略（subdomain/web/network/full/tls；vuln 显式主动检测）即自主扩展资产图（事件驱动、SAN 反哺、预算封顶），Pipeline 降级为内部实现
- **采集引擎边界**：subfinder / dnsx / alterx / naabu / fingerprintx / httpx / tlsx / katana 负责信息收集，nuclei 仅用于显式 `vuln` 策略；已移除独立的 proxify 流量捕获与 interactsh OOB 组件，避免偏离 Agent 自动化资产发现主流程。
- **认证扫描**：项目/扫描级 auth（headers/cookies）贯通 **http_probe / crawl / vuln_scan(nuclei) / api_extract** 四路（此前 api_extract 的 spec 探测不带 cookie，认证站点的 OpenAPI/GraphQL 文档静默 401）；`adapters.katana.headless` 开 JS 渲染爬取（默认关，缺浏览器自动回退）；扫描创建时 cookie 预检，401/403 → `auth_invalid` 扫描事件（过期会话不再静默）
- **bulkdns 批量解析加速**：≥200 名的解析批量默认经公共 DoH（Google/Cloudflare，HTTP/2 持久连接）并保留系统 resolver 回退；显式配置 `adapters.dnsx.resolvers` 时改用指定 resolver，命中集仍走 dnsx 补全 CNAME/CDN/泛解析过滤。纯 Go 实现，无外部二进制依赖
- 所有入口走同一 `planner→scheduler→queue→worker→exec→reduce→merger` 执行路径，无绕过

## 分层（depguard 编译期强制）

```
api / mcp → service → scanner core ← adapter(PD)
```

core/asset、capability 零 ProjectDiscovery 依赖；PD 类型不出 adapter 层。

## 开发

```bash
make lint test build    # 全量校验
go mod tidy             # 改依赖后同步
```

- Go 工具链在 `~/tools/go`（不在默认 PATH，Makefile 已自带）；`GOPROXY=https://goproxy.cn,direct`
- CI：自托管 runner（GitHub 托管受 billing 限制）——`runs-on: self-hosted`，触发仅 push(main) + 手动派发（无 pull_request，fork PR 永不上机）；runner 内存受限（2C/1.9G），CI 走 `make ci XL_LINT=vet`（lint 用 go-vet 档，其余与本地一致）；完整 golangci-lint 本地 `make lint` 跑
- 集成测试用内嵌 SQLite 临时文件库，无外部依赖、无门控
- 配置：`xlens.yaml`（从 `xlens.example.yaml` 复制）+ `XLENS_` 环境变量覆盖（`__` 映射嵌套）；可选 `http_auth` 为控制台和未认证请求增加 HTTP Basic Auth（REST/MCP Bearer 会话不变，公网须配合 HTTPS）
- 部署：[deploy/README.md](deploy/README.md)
