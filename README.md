<div align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset=".github/assets/logo-white.png">
    <img src=".github/assets/logo.png" width="104" alt="XLens">
  </picture>
  <h1>XLens</h1>
  <p><strong>看清公网上的每一个入口。</strong></p>
  <p>面向授权安全团队的确定性攻击面管理平台</p>
</div>

<p align="center">
  <a href="https://github.com/xyuxu03/XLens/releases"><img src="https://img.shields.io/github/v/release/xyuxu03/XLens?style=flat-square" alt="Release"></a>
  <img src="https://img.shields.io/badge/Go-1.27-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go">
  <img src="https://img.shields.io/badge/PostgreSQL-14%2B-4169E1?style=flat-square&logo=postgresql&logoColor=white" alt="PostgreSQL">
  <img src="https://img.shields.io/badge/Vue-3-42B883?style=flat-square&logo=vuedotjs&logoColor=white" alt="Vue">
  <a href="https://modelcontextprotocol.io/"><img src="https://img.shields.io/badge/MCP-ready-8B5CF6?style=flat-square" alt="MCP"></a>
  <img src="https://img.shields.io/badge/platform-linux%2Famd64-2EA44F?style=flat-square" alt="Platform">
</p>

<p align="center">
  <img src=".github/assets/screens/overview.png" alt="XLens 控制台总览" width="100%">
</p>

## 什么是 XLens

XLens 是一个自托管的公网攻击面管理平台。给定根域名或 CIDR，它按固定 Recipe 完成子域发现、端口与服务识别、HTTP/TLS 采集、浏览器爬取、Endpoint/API 提取、指纹识别和漏洞模板检测，并把资产、关系与证据统一写入 PostgreSQL。

控制台用于人工排查，MCP 用于把同一份结果交给 AI Agent 消费。不需要在多个工具之间导出、去重和重新采集。

XLens 不内置 AI 模型，也不做通用 Agent Runtime——采集是确定性的，理解和决策交给上游。

## 特性

- **固定 Recipe，结果可复现**：`subdomain` / `web` / `network` / `full` / `tls` / `vuln` 六种策略，阶段、输入边和执行顺序都是代码常量，不依赖模型临场生成。
- **一条结果链**：所有采集引擎都经过 `exec → reduce → merger`，去重、物化和写库只有一条路径。
- **证据优先**：每个资产都能追溯到 Observation——来源、时间、状态和匹配上下文。
- **浏览器运行时**：可选本地 Chrome/CDP，获取懒加载路由、fetch/XHR 和渲染后的表单；不执行任意脚本，不读取 Cookie、Authorization 或 localStorage。
- **MCP 原生**：资产、关系、Endpoint、TargetCard 和扫描状态直接暴露给 Agent，不在两个平台之间复制侦察逻辑。
- **单二进制交付**：一个静态二进制加一个 `data/` 目录，解压、改配置、启动即可。

## 界面

<table>
  <tr>
    <td width="50%"><img src=".github/assets/screens/scans.png" alt="扫描任务" width="100%"></td>
    <td width="50%"><img src=".github/assets/screens/assets.png" alt="资产中心" width="100%"></td>
  </tr>
  <tr>
    <td width="50%"><img src=".github/assets/screens/endpoints.png" alt="端点 / API" width="100%"></td>
    <td width="50%"><img src=".github/assets/screens/rules.png" alt="规则库与模板" width="100%"></td>
  </tr>
</table>

## 快速开始

### 环境要求

- Linux x86_64（发布包）
- PostgreSQL 14+
- 可选：Chrome/Chromium，用于浏览器运行时采集
- 可选：`pg_dump` / `pg_restore`，用于在线备份与恢复

### 1. 准备数据库

```sql
CREATE USER xlens WITH PASSWORD 'secret';
CREATE DATABASE xlens OWNER xlens;
```

### 2. 下载并解压

```bash
curl -LO https://github.com/xyuxu03/XLens/releases/download/v1.0.0/xlens-1.0.0-linux-amd64.tar.gz
tar xzf xlens-1.0.0-linux-amd64.tar.gz
cd xlens-1.0.0-linux-amd64
cp data/config.example.yaml config.yaml
```

### 3. 修改配置

```yaml
listen: "127.0.0.1:8080"
database:
  dsn: "postgres://xlens:secret@127.0.0.1:5432/xlens?sslmode=disable"
```

### 4. 启动

```bash
./xlens
```

打开 <http://127.0.0.1:8080>。`./xlens` 与 `./xlens web` 等价，`web` 是默认子命令。首次启动会自动执行数据库迁移，第一个注册的账号即 `system_admin`。

发布包解压后只有二进制和 `data/`：

```text
xlens-1.0.0-linux-amd64/
├── xlens
└── data/
    ├── config.example.yaml
    └── rules/
```

`config.yaml`、`logs/`、`cache/` 在首次启动时创建。不需要 `/opt`、`/var/lib` 或 systemd 安装。

### 从源码构建

需要 Go 1.27、Node.js 20+ / pnpm 和 PostgreSQL 14+：

```bash
git clone https://github.com/xyuxu03/XLens.git
cd XLens
(cd web && corepack pnpm install)
make release-pkg VERSION=1.0.0
```

产物位于 `dist/xlens-1.0.0-linux-amd64.tar.gz`。本地开发：

```bash
make run              # 后端 :8080
cd web && pnpm dev    # 前端 :5173
```

## 扫描策略

| 策略 | 适合场景 | 主要阶段 | 主要引擎 |
|---|---|---|---|
| **子域名发现** `subdomain` | 只关心根域下有哪些子域 | 被动枚举 → 主动爆破 → DNS → 证书 SAN | subfinder、brute、dnsx、tlsx |
| **Web 资产发现** `web` | 找网站、URL、接口和 JS 信息 | 子域/DNS → Web 端口探活 → TLS → 爬取 → Endpoint/API | subfinder、dnsx、httpx、katana、apiextract |
| **网络资产发现** `network` | IP/CIDR、端口和非 HTTP 服务 | DNS → 端口扫描 → 协议指纹 → HTTP/TLS | naabu、fingerprintx、httpx、tlsx |
| **全面资产发现** `full` | 日常最完整的资产盘点 | 子域、端口、指纹、HTTP/TLS、爬取、可选浏览器运行时、API/JS、ASN、fuzz、轻量 nuclei | 上述全部 + runtimecrawl、httpfuzz、nuclei |
| **TLS/证书发现** `tls` | 通过证书 SAN 继续扩线 | DNS → 证书采集 → SAN 再解析 | dnsx、tlsx |
| **漏洞发现** `vuln` | 明确要对存活 Web 做漏洞模板检测 | Web 资产发现 → nuclei 模板；可选 DAST 注入检测 | httpx、nuclei、katana |

`full` 不包含 DAST 注入检测。需要深度注入测试时选择 `vuln` 并开启 DAST；弱口令检测使用独立的 `weak_password` pipeline，由 `brutusx` 适配器执行。

## 资产与数据

- **域名与 IP**：子域、A/AAAA、CNAME、PTR、ASN Prefix、CDN 识别
- **端口与服务**：TCP 端口、协议指纹、版本、Banner
- **Web 与 TLS**：URL、状态码、响应头、技术栈、证书 CN/SAN/指纹
- **Endpoint / API**：方法、URL、参数、来源、认证要求、置信度
- **运行时采集**：SPA 路由、懒加载请求、fetch/XHR、渲染后表单
- **暴露面检测**：敏感信息、弱口令、漏洞模板结果
- **关系与时间线**：资产边、Observation、扫描事件、页面监控变化

## 规则与模板

发布包直接携带完整上游模板和精选模板，不嵌入二进制：

| 路径 | 内容 |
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

## 配置

| 配置 | 用途 |
|---|---|
| `listen` | REST / SSE / MCP 共用监听地址 |
| `database.dsn` | PostgreSQL DSN，也可用 `XLENS_DATABASE__DSN` |
| `adapters.nuclei.template_dirs` | 自定义模板目录；留空使用 `data/rules/nuclei/` |
| `adapters.dnsx.resolvers` | 自定义 DNS resolver |
| `adapters.subfinder.sources` | 被动子域源 |
| 设置 → 代理池 | 平台默认出站代理与项目代理选择 |
| 设置 → 运行与安全 | 速度档位、禁扫范围、HTTP 认证门禁、viewer 脱敏 |
| 设置 → MCP 中心 | MCP Token、工具白名单、全局/逐工具开关 |

环境变量前缀为 `XLENS_`，`__` 映射嵌套：

```bash
XLENS_DATABASE__DSN='postgres://xlens:secret@127.0.0.1:5432/xlens?sslmode=disable' \
XLENS_LISTEN='127.0.0.1:8080' \
./xlens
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
| [规则数据](internal/rules-data/) | 模板、指纹、字典与 CDN 数据 |

## 已知限制

- **只支持 PostgreSQL**：没有 SQLite 运行模式。
- **单进程、单实例数据库**：不提供多节点协调，也不依赖 Redis/MongoDB。
- **不内置 AI**：模型分析、语义理解和攻击路径推理由上游 Agent 通过 MCP 完成。
- **DAST 依赖模板库**：只有模板库包含 `dast/` 模板时才会执行注入检测。
- **弱口令会触发锁定**：默认 `ModeCautious`，仍应根据目标策略控制尝试规模。
- **未做第三方资产召回对照**：数据质量和覆盖范围应以同靶标 benchmark 为准，不靠主观描述。

## 安全与授权

> [!WARNING]
> XLens 仅限安全研究、红蓝对抗与**获得明确授权**的资产排查。使用者必须遵守所在地法律法规及目标系统的授权范围。开发者不对任何未授权使用承担责任。

- 发现安全问题请通过 GitHub Security Advisories 私下报告，不要在公开 Issue 中披露。
- API Key、数据库密码、MCP Token 只在写入时提交，服务端不回显明文。
- 公网部署请置于 HTTPS 反向代理后，启用 HTTP 认证门禁，并按最小权限签发 MCP Token。
- 扫描前必须确认目标授权范围；禁扫域名与 CIDR 只是工程保护，不替代授权。

## 致谢

XLens 的采集能力建立在 [ProjectDiscovery](https://github.com/projectdiscovery) 开源工具之上，包括 subfinder、dnsx、naabu、httpx、tlsx、katana 和 nuclei。控制台使用 Vue 3 与 Vite 构建，数据存储使用 PostgreSQL。
