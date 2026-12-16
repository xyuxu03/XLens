# Module Map

当前版本的单页地图：进程形态、模块分层与前端结构。以根 [README.md](../README.md) 与 [deploy/README.md](../deploy/README.md) 为准。

## 运行形态

- 单个 Go 进程 + 单个 PostgreSQL 数据库；Web 控制台内嵌进二进制（`internal/webui`）。
- 同端口单入口：REST（`/api/v1/...`）+ SSE 事件 + streamable-HTTP MCP（`/mcp`、`/mcp/core`）。
- 存储边界：PostgreSQL 是唯一生产数据库；不提供多节点协调，运行时不依赖 Redis/MongoDB。
- 执行模型：发现策略（`subdomain|web|network|full|tls|vuln`）编译为**固定 Recipe**，阶段按持久化 ordinal 顺序执行、阶段内并行；用户可定义的 Pipeline/DAG 执行面已移除，所有任务（含 page watch）都走同一固定 Recipe。

## 后端模块（`internal/`）

| 模块 | 职责 |
| --- | --- |
| `api` | REST 路由层：projects/targets/scans/assets/endpoints/policies/schedules/notify/users/audit/system/`/assets/export` |
| `mcp` | Model Context Protocol 服务：`/mcp` 全量工具、`/mcp/core` 六工具精简入口、stdio 子命令 |
| `auth` | 账号/JWT 会话、角色（admin / system_admin / viewer）、MCP token |
| `service` | 用例编排：扫描生命周期、批次、页面监控、通知、设置 |
| `scanner` | planner（固定 Recipe 编译）→ scheduler → queue → worker → exec → reduce → merger |
| `capability` | 各能力契约与实现（resolve / http_probe / web / tls / crawl / vuln 等） |
| `adapter` | ProjectDiscovery 适配层（subfinder / dnsx / naabu / httpx / katana / nuclei 等），PD 类型不出此层 |
| `core/asset` | 资产、边、finding、观测模型与存储契约（零 PD 依赖） |
| `extract` | 端点/API 提取、敏感信息检测（内置规则 + 自定义 YAML detector） |
| `discovery` / `recon` | 发现编排与固定 Recipe 定义 |
| `enrich` | 资产富化：ICP 备案、GitHub 代码泄露、NVD CVE |
| `notify` | 通知渠道（WPS 群机器人 webhook 等） |
| `resources/rules` | 指纹语料、字典、Nuclei 种子模板源码资产（构建时装配到发布包 `<data>/`） |
| `rulesdata` | 运行时规则资源加载器（读取 `<data>/fingerprints`、`cdn`、`dicts`、`nuclei`） |
| `storage` | PostgreSQL 存储实现、初始化 schema、备份/恢复、worker 计划持久化 |
| `webui` | 内嵌控制台静态资源 |

> `third_party/mssqlsingleton`：`denisenkom/go-mssqldb` 的空包替身（根 go.mod `replace` 指向）。brutus 与 nuclei 各自携带一个 mssql 驱动，此 shim 保证 `database/sql` 只注册一次（重复注册启动即 panic）。

## 分层（depguard 编译期强制）

```text
api / mcp → service → scanner core ← adapter(PD)
```

`core/asset`、`capability` 零 ProjectDiscovery 依赖；所有入口走同一条 `planner→scheduler→queue→worker→exec→reduce→merger` 执行路径。

## 前端控制台（`web/`）

- TanStack Router + React Query + React Table + Tailwind v4 + shadcn/ui；路由树 `src/routeTree.gen.ts` 由 router 插件生成。
- `src/api/`：框架无关传输层（base-url / http / auth-fetch / auth-session / errors）+ 按域拆分的 fetcher（scan、asset、endpoint、policy、schedule、notify、pagewatch、mcp、intel、icp、audit、system…）+ `query-keys.ts` key 工厂 + 全局 `Api` 命名空间类型（`src/api/types/*.d.ts`）。
- `src/features/`：dashboard、projects、scans、schedules、assets（16 维度 + 画像 + 图谱 + 风险巡航）、endpoints、sensitive-rules、page-watches、icp、intel、rules、settings（runtime/proxy/cdn/enrich/notifications/mcp/users/audit）。
- `src/components/`：`data-table/server-data-table`（服务端分页表格）+ `components/workbench`（ResultWorkbench slot 包装、服务端资产导出按钮）+ shadcn ui 组件与布局。

## 开发与交付

```bash
make lint test build    # 后端校验
make ci                 # 本地全量门禁（含 web typecheck/lint/test/build）
make test-pg TEST_DSN='postgres://…'   # PG 集成测试
make release-pkg        # 发布包：二进制 + config.yaml + rules + systemd + docs
```

- `bench/`：`xlens-bench` 公开接口基准（对运行中的实例，dev-only）。
- 部署、在线备份/恢复、升级回滚与 systemd 单元见 [deploy/README.md](../deploy/README.md)。
