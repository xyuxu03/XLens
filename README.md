# XLens

**面向授权安全测试的确定性公网资产采集平台。**

子域、DNS、端口、HTTP/TLS、浏览器运行时、Endpoint/API、指纹、弱口令与漏洞模板统一进入同一套扫描链路；结果以资产、关系、Observation 和 Endpoint 持久化，并通过 MCP 直接交给上游 AI Agent 消费。

[![Release](https://img.shields.io/badge/release-v1.0.0-4c6bff?style=flat-square)](https://github.com/xyuxu03/XLens/releases)
[![Go](https://img.shields.io/badge/Go-1.27-00ADD8?style=flat-square&logo=go)](https://go.dev/)
[![PostgreSQL](https://img.shields.io/badge/PostgreSQL-14%2B-4169E1?style=flat-square&logo=postgresql)](https://www.postgresql.org/)
[![Vue](https://img.shields.io/badge/Vue-3-42b883?style=flat-square&logo=vuedotjs)](https://vuejs.org/)
[![MCP](https://img.shields.io/badge/MCP-ready-blueviolet?style=flat-square)](https://modelcontextprotocol.io/)
[![Deploy](https://img.shields.io/badge/deploy-single%20binary-2ea44f?style=flat-square)](https://github.com/xyuxu03/XLens/releases/latest)

> [!WARNING]
> 本项目仅限安全研究、红蓝对抗与**获得明确授权**的资产排查。使用者必须遵守所在地法律法规及目标系统的授权范围。开发者不对任何未授权使用承担责任。

---

## 为什么是 XLens

很多扫描器只解决“发起扫描”这一瞬间：结果散落在日志、临时文件和不同工具之间，下一次扫描还要重新采集。

XLens 把发现流程固定下来：

- **固定 Recipe**：策略不是模型临时生成的 DAG，阶段、输入边和顺序都是代码常量；
- **统一结果链**：所有扫描器都走 `exec → reduce → merger`，没有第二套写库路径；
- **证据优先**：资产不是凭空出现，Observation 记录来源、时间、状态和匹配上下文；
- **可选浏览器 Runtime**：静态爬取之外，用本地 Chrome/CDP 获取懒加载路由、fetch/XHR 和渲染表单；
- **MCP 原生**：资产、关系、Endpoint、TargetCard、扫描状态直接供 AI Agent 读取，不在两个平台之间复制侦察逻辑；
- **便携交付**：一个静态二进制 + 一个 `data/` 目录，解压、改配置、启动即可。

XLens 不内置 AI 模型，也不做通用 Agent Runtime。它负责确定性地把公网资产找全、验证、去重并保存下来。

## 界面

<div align="center">
  <img src=".github/assets/screens/overview.png" alt="业务总览" width="100%">
</div>

<table>
  <tr>
    <td width="50%"><img src=".github/assets/screens/assets.png" alt="资产中心"></td>
    <td width="50%"><img src=".github/assets/screens/endpoints.png" alt="端点 / API"></td>
  </tr>
  <tr>
    <td width="50%"><img src=".github/assets/screens/rules.png" alt="规则库与模板"></td>
    <td width="50%"><img src=".github/assets/screens/settings-security.png" alt="运行与安全设置"></td>
  </tr>
</table>

## 快速开始

### 运行发布版

从 [Releases](https://github.com/xyuxu03/XLens/releases/latest) 下载便携包：

```bash
tar xzf xlens-1.0.0-linux-amd64.tar.gz
cd xlens-1.0.0-linux-amd64
cp data/config.example.yaml config.yaml
# 修改 config.yaml 中的 database.dsn
./xlens web
```

打开 <http://127.0.0.1:8080>，首次启动注册的账号自动成为 `system_admin`。

默认以二进制所在目录为根：

```text
xlens-1.0.0-linux-amd64/
├── xlens
├── config.yaml
├── data/        # rules + 运行期 auth-secret / 实例锁
├── logs/
└── cache/
```

不需要 `/opt`、`/var/lib` 或 systemd 安装。数据库只支持 PostgreSQL；服务本身只需要 PostgreSQL，`xlens backup` / `xlens restore` 额外使用宿主机的 `pg_dump` / `pg_restore`。

### 从源码构建

环境要求：**Go 1.27**、**Node.js 20+ / pnpm**、**PostgreSQL 14+**。

```bash
cd web && corepack pnpm install && cd ..
make release-pkg VERSION=1.0.0
```

产物位于 `dist/xlens-1.0.0-linux-amd64.tar.gz`。开发模式：

```bash
make run          # 后端
cd web && pnpm dev
```

## 六种发现策略

| 策略 | 适合场景 | 主要阶段 | 主要引擎 |
|---|---|---|---|
| **子域名发现** `subdomain` | 只关心根域下有哪些子域 | 被动枚举 → 主动爆破 → DNS → 证书 SAN | subfinder、brute、dnsx、tlsx |
| **Web 资产发现** `web` | 找网站、URL、接口和 JS 信息 | 子域/DNS → Web 端口探活 → TLS → 爬取 → Endpoint/API | subfinder、dnsx、httpx、katana、apiextract |
| **网络资产发现** `network` | IP/CIDR、端口和非 HTTP 服务 | DNS → 端口扫描 → 协议指纹 → HTTP/TLS | naabu、fingerprintx、httpx、tlsx |
| **全面资产发现** `full` | 日常最完整的资产盘点 | 子域、端口、指纹、HTTP/TLS、爬取、可选浏览器 Runtime、API/JS、ASN、fuzz、轻量 nuclei | 上述全部 + runtimecrawl、httpfuzz、nuclei |
| **TLS/证书发现** `tls` | 通过证书 SAN 继续扩线 | DNS → 证书采集 → SAN 再解析 | dnsx、tlsx |
| **漏洞发现** `vuln` | 明确要对存活 Web 做漏洞模板检测 | Web 资产发现 → nuclei 模板；可选 DAST 注入检测 | httpx、nuclei、katana |

`full` 不包含 DAST 注入检测；需要深度注入测试时选择 `vuln` 并开启 DAST。弱口令检测使用独立 `weak_password` pipeline，由 `brutusx` 适配器执行。

## 资产面

- **域名与 IP**：子域、A/AAAA、CNAME、PTR、ASN Prefix、CDN 识别；
- **端口与服务**：TCP 端口、协议指纹、版本、Banner；
- **Web 与 TLS**：URL、状态码、响应头、技术栈、证书 CN/SAN/指纹；
- **Endpoint / API**：方法、URL、参数、来源、认证要求、置信度；
- **运行时采集**：SPA 路由、懒加载请求、fetch/XHR、渲染后表单；
- **暴露面检测**：敏感信息、弱口令、漏洞模板结果；
- **关系与时间线**：资产边、Observation、扫描事件、页面监控变化。

## 规则与模板

发布包直接携带完整上游模板和精选模板，不嵌入二进制：

| 资产 | 内容 |
|---|---|
| `data/rules/nuclei/` | **14,910** 个 YAML；社区 14,633、自收集 277；含 **251** 个 DAST 模板 |
| `data/rules/fingerprints/` | `webapp.json` 8,769 条 + 43 条精选指纹 |
| `data/rules/dicts/` | 子域爆破 19,706 条、Web 目录 1,345 条、弱口令用户名 58 个 / 密码 291 个 |
| `data/rules/cdn/` | 20 条 CDN 后缀规则 |

模板库会递归加载 `http/`、`dns/`、`dast/`、`workflows/` 等子目录。控制台「规则库 → 模板同步」可以在线更新官方模板，也可以直接替换 `data/rules/nuclei/`。

## MCP 接入

在控制台「设置 → MCP 中心」签发 Token，然后配置 MCP 客户端：

```json
{
  "mcp": {
    "xlens": {
      "type": "remote",
      "url": "http://127.0.0.1:8080/mcp",
      "headers": {
        "Authorization": "Bearer xlmcp_..."
      }
    }
  }
}
```

`/mcp/core` 只暴露 6 个任务工具，适合最小自动化面：

```text
recon_start → recon_wait → recon_results → asset_profile
                         ↘ recon_status / recon_stop
```

`/mcp` 保留完整高级工具：项目、扫描、资产图谱、Endpoint、TargetCard、漏洞、情报和原子能力调用。所有工具与 REST 共用同一 service 层，不绕过 `planner → scheduler → queue → worker → exec → reduce → merger` 主链。

## 架构

```mermaid
flowchart LR
  UI["浏览器控制台<br/>REST · SSE"] --> API
  AI["MCP 客户端<br/>Bearer Token"] --> API

  subgraph APP["XLens 单进程"]
    API["API / MCP"] --> PLAN["固定 Recipe<br/>Planner"]
    PLAN --> SCHED["Scheduler"]
    SCHED --> QUEUE["PostgreSQL Job Queue"]
    QUEUE --> WORKER["Worker"]
    WORKER --> EXEC["Adapters<br/>subfinder · dnsx · naabu · httpx<br/>tlsx · katana · runtimecrawl<br/>nuclei · apiextract · httpfuzz"]
    EXEC --> REDUCE["Reducer"]
    REDUCE --> MERGE["Merger / 去重"]
    MERGE --> DB[("PostgreSQL")]
  end

  API --> DB
```

阶段按持久化 ordinal 顺序执行，阶段内并行；证书 SAN 最多展开一次，没有无界反馈轮次。每个 Job 一个 emitter，终态强制 flush，批量写入在单个 PostgreSQL 事务内完成。

## 功能矩阵

| 模块 | 能力 |
|---|---|
| **发现策略** | subdomain / web / network / full / tls / vuln；固定阶段、范围校验、展开预估 |
| **采集引擎** | subfinder、dnsx、bulkdns、naabu、fingerprintx、httpx、tlsx、katana、runtimecrawl、nuclei、apiextract、httpfuzz、brutusx |
| **浏览器 Runtime** | 本地 Chrome/CDP；懒加载路由、fetch/XHR、渲染表单；不执行任意脚本、不读取 Cookie/Authorization/localStorage |
| **资产治理** | 资产、边、Endpoint、Observation、TargetCard、敏感信息、漏洞、页面监控 |
| **扫描编排** | PostgreSQL 持久化队列、租约、重试、暂停/取消、批次、调度计划、Worker 热调 |
| **规则库** | 指纹、CDN、字典、完整 Nuclei 模板、在线同步、单模板 Dry Run |
| **MCP** | `/mcp/core` 六工具 + `/mcp` 完整工具面；Token 白名单、逐工具开关、统一审计 |
| **安全** | 项目 Scope、禁扫范围、Bearer 鉴权、HTTP 认证门禁、viewer 脱敏、审计日志 |
| **交付** | 单静态二进制 + `data/`；在线备份/恢复；PostgreSQL 自动迁移 |

## 常用配置

| 配置 | 用途 |
|---|---|
| `listen` | REST / SSE / MCP 共用监听地址 |
| `database.dsn` | PostgreSQL DSN，也可用 `XLENS_DATABASE__DSN` |
| `adapters.nuclei.template_dirs` | 自定义模板目录；留空使用 `data/rules/nuclei/` |
| `adapters.dnsx.resolvers` | 自定义 DNS resolver |
| `adapters.subfinder.sources` | 被动子域源 |
| 设置 → 代理池 | 平台默认出站代理与项目代理选择 |
| 设置 → 运行与安全 | 速度档位、禁扫范围、HTTP 认证门禁 |
| 设置 → MCP 中心 | MCP Token、工具白名单、全局/逐工具开关 |

环境变量前缀为 `XLENS_`，`__` 映射嵌套，例如：

```bash
XLENS_DATABASE__DSN='postgres://xlens:secret@127.0.0.1:5432/xlens?sslmode=disable' \
XLENS_LISTEN='127.0.0.1:8080' \
./xlens web
```

## 开发与验证

```bash
# 后端
go test -race -count=1 ./...
go vet ./...
CGO_ENABLED=0 go build ./...

# PostgreSQL 集成测试
XLENS_TEST_DSN='postgres://xlens@127.0.0.1:5432/xlens_test?sslmode=disable' \
  go test -count=1 ./internal/storage/... ./cmd/xlens

# 前端
cd web
pnpm typecheck
pnpm lint
pnpm test
pnpm build
```

发布构建使用：

```bash
CGO_ENABLED=0 go build -trimpath -buildvcs=false \
  -ldflags='-s -w -buildid= -X github.com/xyuxu/xlens/internal/version.Version=1.0.0' \
  -o xlens ./cmd/xlens
```

## 文档

| 文档 | 内容 |
|---|---|
| [模块地图](docs/module-map.md) | 包边界、依赖方向与运行时索引 |
| [API](internal/api/README.md) | REST 路由、鉴权与响应契约 |
| [MCP](internal/mcp/README.md) | 工具目录、Token、策略与审计 |
| [扫描执行](internal/scanner/exec/README.md) | Executor、Emitter、批处理与限速 |
| [调度](internal/scanner/scheduler/README.md) | Recipe、物化、租约与终态 |
| [存储](internal/storage/README.md) | PostgreSQL schema、事务与迁移 |
| [部署](deploy/README.md) | 便携启动、备份、恢复与升级 |
| [规则数据](internal/rules-data/README.md) | 模板、指纹、字典与 CDN 数据 |

## 诚实边界

- **只支持 PostgreSQL**：没有 SQLite 运行模式。
- **单进程、单实例数据库**：不提供多节点协调，也不依赖 Redis/MongoDB。
- **不内置 AI**：模型分析、语义理解和攻击路径推理由上游 Agent 通过 MCP 完成。
- **DAST 依赖模板库**：只有模板库包含 `dast/` 模板时才会执行注入检测。
- **弱口令会触发锁定**：默认 `ModeCautious`，仍应根据目标策略控制尝试规模。
- **未做第三方资产召回对照**：数据质量和覆盖范围应以同靶标 benchmark 为准，不靠主观描述。

## 安全说明

- 发现安全问题请通过 GitHub Security Advisories 私下报告，不要在公开 Issue 中披露。
- API Key、数据库密码、MCP Token 只在写入时提交，服务端不回显明文。
- 公网部署请置于 HTTPS 反向代理后，启用 HTTP 认证门禁，并按最小权限签发 MCP Token。
- 扫描前必须确认目标授权范围；禁扫域名与 CIDR 只是工程保护，不替代授权。

## 免责声明

本项目仅供安全研究与授权测试。开发者不对任何非法使用或由此产生的后果承担责任。
