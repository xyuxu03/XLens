# XLens

面向 AI Agent 的资产发现 / 资产情报平台。统一封装 ProjectDiscovery 能力，提供 Web REST 与 MCP 双入口，资产自动成图（含 TLS SAN 反哺回路）。

```
Domain → Subdomain → IP → Port → Service → URL → Technology/Certificate/CDN/ASN
                ▲                    │
                └── TLS SAN 反哺 ←──┘
```

## 核心特性

- **统一的资产/任务/能力模型**：ProjectDiscovery 只是底层能力实现（零 fork、零源码复制，全部 Go dependency + vendor）
- **Discovery Pipeline**：事件驱动反哺（子域→解析→HTTP 探测→TLS→SAN 发现新子域→再入发现），预算与去重收敛控制
- **Agent 安全**：项目级 scope 白名单（域/CIDR），service 层强制校验，REST/MCP 行为一致
- **双入口**：REST（OpenAPI 3.1，SSE 实时任务流）+ MCP（官方 go-sdk，stdio / streamable-http）
- **能力**：subfinder（被动子域）、dnsx（DNS/CDN/wildcard）、httpx（HTTP/指纹/CDN）、tlsx（证书/SAN/JARM）、alterx（排列生成+验证）、naabu（端口扫描，connect 默认 / SYN 特权 profile 可选）、ASN（Cymru DNS WHOIS 自实现）、katana（Web 爬取，无浏览器）、nuclei（漏洞扫描，模板本地同步 + OOB 可选联动）

## 快速开始

### Docker（生产形态）

```bash
docker compose up -d --build
curl -H 'Authorization: Bearer change-me' http://localhost:8080/api/v1/health
```

镜像构建完全离线（vendor 目录），不需要访问 GitHub。

### 本地（内存模式，无需数据库）

```bash
cp xlens.example.yaml xlens.yaml   # token 默认 change-me
./xlens serve --mem
```

或一键演示（真实网络，目标 scanme.sh）：

```bash
./demo/run.sh scanme.sh
```

## API 使用

```bash
TOKEN='Authorization: Bearer change-me'
BASE='http://127.0.0.1:8080/api/v1'

# 项目（scope 白名单）
curl -X POST -H "$TOKEN" -H 'Content-Type: application/json' \
  -d '{"name":"acme","scope_domains":["example.com"],"scope_cidrs":["10.0.0.0/8"]}' $BASE/projects

# 被动情报链路（长任务，202 + task_id；wait_sec 可同步等待）
curl -X POST -H "$TOKEN" -H 'Content-Type: application/json' \
  -d '{"project_id":"<pid>","recipe":"passive_recon","params":{"domain":"example.com"},"wait_sec":60}' $BASE/tasks

# SSE 实时事件
curl -N -H "$TOKEN" $BASE/tasks/<task_id>/events

# 资产查询 / 关系图
curl -H "$TOKEN" "$BASE/assets?project_id=<pid>&type=subdomain"
curl -H "$TOKEN" "$BASE/assets/<asset_id>/graph"
```

REST 全量契约见 `docs/openapi.yaml`。

## MCP（AI Agent 接入）

- HTTP（同端口）：`/mcp`（streamable-http，与 REST 同鉴权）
- stdio：`xlens mcp`

工具：`discover_domain / resolve_dns / generate_subdomains / probe_http / inspect_tls / scan_ports / discover_asn / query_assets / get_asset / get_task / cancel_task / list_capabilities`（长任务返回 task 句柄，Agent 可轮询 `get_task`）。

配置示例（Claude/其他 MCP client）：

```json
{ "mcpServers": { "xlens": {
    "type": "http",
    "url": "http://127.0.0.1:8080/mcp",
    "headers": { "Authorization": "Bearer change-me" }
} } }
```

## 配置（`xlens.yaml` + `XLENS_` 环境变量覆盖，`__` 映射嵌套）

| 键 | 默认 | 说明 |
|---|---|---|
| `listen` | 127.0.0.1:8080 | HTTP/MCP 监听 |
| `token` | 空 | Bearer Token（空=不鉴权，仅本地） |
| `database.dsn` | postgres://localhost/xlens | PostgreSQL |
| `engine.capabilities.<cap>` | - | per-capability 并发/超时/重试 |
| `adapters.subfinder.provider_config` | 空 | subfinder provider-config.yaml 路径（被动源 API keys） |
| `adapters.dnsx.resolvers` | 库默认 | 自定义 resolver（避开 DNS 污染必配） |
| `oob.*` | 关闭 | interactsh OOB 可选组件（未配置即不启用） |

## 开发

```bash
make lint test build    # 全量校验
make it                 # 网络冒烟（scanme.sh；需 XL_IT_NETWORK=1）
go mod tidy && go mod vendor   # 改依赖后必须重新 vendor
```

文档：[架构设计](docs/architecture.md) · [实施计划](docs/implementation-plan.md) · [开发环境](docs/dev-environment.md) · [ADR](docs/adr/)

## 分层（depguard 编译期强制）

```
api / mcp → service → core(asset/task/pipeline/event) ← adapter(subfinder/dnsx/httpx/tlsx/naabu/alterx/mapcidr/asn)
```

core 与 capability 零 ProjectDiscovery 依赖；PD 类型不出 adapter 层。
