# XLens

面向 AI Agent 的 **Scanner Platform + Asset Intelligence Platform**。ProjectDiscovery 只是底层扫描引擎；XLens 提供批量扫描、策略控制、持久化任务队列、观测时间线与 REST/MCP 双入口。

```
Domain → Subdomain → IP → Port → Service → URL → Technology/Certificate/CDN/ASN
                 ▲                    │
                 └── TLS SAN 反哺 ←──┘
```

> **状态**：M0–M7 完成 + 单二进制化 + 审计修复完成（P0–P8 已落地，web-only）。`xlens` = Scanner Core + REST + MCP + Web 控制台（Vue 已内嵌，首启注册即 system_admin，见 [ADR 0007](docs/adr/0007-single-binary.md)）；`make all` 全绿，CI 覆盖前后端；E2E（domain/ip/cidr + 两阶段确认 + 账号系统）通过；真网审计修复与统一出站代理见 [ADR 0008](docs/adr/0008-proxy-and-scan-side-enforcement.md)。

## 文档

- [架构设计](docs/architecture.md)
- [开发规划](docs/development-plan.md)（里程碑 M1–M7）
- ADR：[0001 分层与依赖规则](docs/adr/0001-monorepo-and-layers.md) · [0002 CIDRTool 与反向边](docs/adr/0002-cidrtool-and-reversed-relations.md) · [0003 持久化队列](docs/adr/0003-scanner-core-persistent-queue.md) · [0004 强类型契约与展开预算](docs/adr/0004-typed-contracts-expansion-budget.md) · [0005 Observation/Policy/限速](docs/adr/0005-observation-policy-rate.md) · [0006 单能力/retry-rescan/WebApp/Phase2](docs/adr/0006-single-capability-retry-webapp.md) · [0007 单二进制/SQLite/web 单模式](docs/adr/0007-single-binary.md) · [0008 出站代理/扫侧强制](docs/adr/0008-proxy-and-scan-side-enforcement.md) · [0009 事件驱动发现策略](docs/adr/0009-discovery-strategy-event-driven.md) · [0010 流程编排](docs/adr/0010-pipeline-orchestration.md) · [0011 Guard 代理逐跳强制](docs/adr/0011-guard-proxy-per-hop-enforcement.md) · [0012 流量捕获与 massdns 加速器](docs/adr/0012-traffic-capture-and-massdns.md) · [0013 认证收口与捕获阶段](docs/adr/0013-auth-extraction-and-capture-stage.md)
- [开发环境](docs/dev-environment.md) · [部署](deploy/README.md)

## 入口

- **启动**：`./xlens` 裸跑即 Web 控制台（REST + MCP 同端口；等价 `./xlens web`，支持 `./xlens --data-dir <dir>` 等 flag 直跑）。辅助子命令：`xlens mcp`（stdio）、`xlens user`（账号）、`xlens migrate`、`xlens version`
- **REST**：`GET /api/v1/...`（projects 含 scope/egress PATCH 与 `DELETE /projects/:id` 级联删除、targets/parse、policies、pipelines、capabilities、scans 全生命周期 + summary/targets/results?type= + report?format= + events?since= 增量轮询 + `DELETE /scans/:id`（仅终态可删，资产保留）、assets/urls/endpoints/apis/profiles），Bearer 鉴权；auth（login/register/refreshToken/setup-status）+ users 管理（system_admin）；扫描与项目 ID 支持纯数字公开序号（如 `/api/v1/scans/1`）与完整 id 双寻址；viewer 角度 secret 资产值与原始匹配上下文自动脱敏（agent/admin 明文）；**审计日志**（`GET /audit-logs`，system_admin 专属）——登录成败、注册、用户/Token 管理、scope/egress 变更、删除操作、渠道 CRUD 全留痕（REST 与 MCP 工具调用同源归因：控制台用户 / `mcp:<name>` / agent / local），fire-and-forget 写入不影响业务，保留期随 `events.retention_days`；前端"设置 → 审计日志"可过滤查询；**流量捕获**（Phase 2，ADR 0012）——`GET /capture/config` 运行态 + `GET /capture/ca` 根证书下载
- **MCP**：`/mcp` streamable-HTTP（同一端口、同一 Bearer——静态 token 或控制台 JWT 均可）或 `xlens mcp`（stdio，本地免鉴权）——70 个工具（发现 discover_assets 家族 / 项目（含 delete_project）/ 扫描（含 delete_scan）/ 便捷 scan_* / 单能力 / 查询 / 画像 / 元信息 / OOB）；列表类输出为分页信封 + 紧凑值（verbose=true 取全字段），上下文友好（M5.1）
- **发现策略（ADR 0009）**：`POST /api/v1/discoveries` + MCP `discover_assets`——目标 + 策略（subdomain/web/network/full/tls）即自主扩展资产图（事件驱动、SAN 反哺、预算封顶），Pipeline 降级为内部实现
- **流量捕获（Phase 2，ADR 0012）**：内嵌 proxify MITM 正向代理（默认关，`proxy.capture_enabled`）——浏览器/扫描流量经它流过即自动落入归因项目端点表（`traffic_capture` 来源、authoritative 置信度），HTTPS 解密需安装 `GET /api/v1/capture/ca` 下的根证书；项目 scope 非空时范围外命中丢弃；(method,url) 30s 去抖防写放大；扫描链式捕获 = `proxy.url` 指向捕获监听地址 + 项目 `use_proxy`
- **捕获进流水线（ADR 0013）**：`traffic_capture` **可作为扫描阶段**——复用 katana 作流量驱动器，流量过 per-job MITM 捕获窗口（上游链经 guard 代理，逐跳 scope/egress 不破），两路产出都落 `crawl_records` 供 `api_extract` 消费：爬虫链接视图（候选）+ MITM 交换视图（authoritative 端点）。新内置模板 **`traffic_api`**（http→capture→api）；`full_recon` 含 optional capture 阶段但**默认惰性**（无流量无 finding，扫描 override `capability.capture.enabled=true` 开启）
- **认证扫描（ADR 0013）**：项目/扫描级 auth（headers/cookies）贯通 **http_probe / crawl / vuln_scan(nuclei) / api_extract** 四路（此前 api_extract 的 spec 探测不带 cookie，认证站点的 OpenAPI/GraphQL 文档静默 401）；`adapters.katana.headless` 开 JS 渲染爬取（默认关，缺浏览器自动回退）；扫描创建时 cookie 预检，401/403 → `auth_invalid` 扫描事件（过期会话不再静默）
- **massdns 批量解析加速器（可选，ADR 0012）**：`adapters.brute.massdns_path` 配置外部二进制后，≥200 名的解析批量经 massdns（命中集仍走 dnsx 补全 CNAME/CDN/泛解析过滤）；默认空 = 纯 Go 原生路径（单二进制形态不变），失败自动回退原生
- 所有入口走同一 `planner→scheduler→queue→worker→exec→reduce→merger` 执行路径，无绕过

## 分层（depguard 编译期强制）

```
api / mcp → service → scanner core ← adapter(PD)
```

core/asset、capability 零 ProjectDiscovery 依赖；PD 类型不出 adapter 层。

## 开发

```bash
make lint test build    # 全量校验
go mod tidy && go mod vendor   # 改依赖后必须重新 vendor
```

- Go 工具链在 `~/tools/go`（不在默认 PATH，Makefile 已自带）
- CI：自托管 runner（GitHub 托管受 billing 限制）——`runs-on: self-hosted`，触发仅 push(main) + 手动派发（无 pull_request，fork PR 永不上机）；runner 内存受限（2C/1.9G），CI 走 `make ci XL_LINT=vet`（lint 用 go-vet 档，其余与本地一致）；完整 golangci-lint 本地 `make lint` 跑
- 集成测试用内嵌 SQLite 临时文件库，无外部依赖、无门控（ADR 0007）
- 配置：`xlens.yaml`（从 `xlens.example.yaml` 复制）+ `XLENS_` 环境变量覆盖（`__` 映射嵌套）
