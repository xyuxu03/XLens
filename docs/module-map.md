# XLens 模块地图

> 本文是所有包级 README 的索引与统一口径。写 README 前先读
> [module-readme-template.md](module-readme-template.md)，并对照 `.golangci.yml` 的 depguard 规则。

## 分层（编译期强制）

```
cmd/xlens                    装配与进程生命周期（唯一 main）
   │
   ├─ internal/api            REST 传输层（/api/v1）
   ├─ internal/mcp            MCP 传输层（/mcp/core、/mcp、stdio）
   │        │
   │        ▼
   ├─ internal/service        业务编排唯一缝（REST/MCP/CLI 共用）
   │        │
   │        ├─ internal/discovery   面向用户的策略目录 → 固定 recon recipe
   │        ├─ internal/recon       固定、有界的侦察 recipe
   │        ├─ internal/capability  PD 无关的能力契约（输入/输出类型）
   │        └─ internal/scanner/*   执行引擎
   │                │
   │                ▼
   ├─ internal/core/*         领域模型（零 PD 依赖）
   └─ internal/adapter/*      ProjectDiscovery 适配器（PD 类型不出口）
```

depguard 红线（`.golangci.yml`）：

- `internal/core/**` 与 `internal/capability/**` 不得 import `github.com/projectdiscovery`。
- `internal/api/**`、`internal/mcp/**` 不得 import `internal/adapter`、`internal/storage`（必须走 service）。
- `internal/service/**` 不得 import `internal/adapter`（适配器在 `cmd/xlens` 注入）。
- `internal/adapter/**` 不得 import `internal/api`、`internal/mcp`、`internal/service`。

## 执行主链路

```
planner → scheduler → queue → worker → exec → reduce → merger
   │          │                              │
   │          └─ cancel / rate / count       └─ capability（能力契约）
   └─ policy / pipeline / model / target
```

任何入口（REST、MCP、CLI）都走同一条链路，不存在旁路。

## 包索引

### 入口与基础设施

| 包 | 一句话 | README |
|---|---|---|
| cmd/xlens | 进程入口：加载配置、装配全部依赖、启动 REST/MCP/Web | [README](../cmd/xlens/README.md) |
| cmd/xlens-bench | 开发用基准命令，对授权目标跑扫描并输出对比报告 | [README](../cmd/xlens-bench/README.md) |
| internal/config | 配置结构、默认值、YAML/环境变量加载与校验 | [README](../internal/config/README.md) |
| internal/dirs | 单二进制自包含的 config/data/logs/cache 目录解析 | [README](../internal/dirs/README.md) |
| internal/logging | 基于大小的滚动文件 writer + slog 双写装配 | [README](../internal/logging/README.md) |
| internal/version | 构建版本戳（ldflags 注入） | [README](../internal/version/README.md) |
| internal/cronexpr | 最小 5 段 cron 解析与下次触发时间 | [README](../internal/cronexpr/README.md) |
| internal/netx | 统一出站代理抽象（http/https/socks5） | [README](../internal/netx/README.md) |

### 领域模型（core）

| 包 | 一句话 | README |
|---|---|---|
| internal/core/asset | 资产、发现、关系图与可序列化模型 | [README](../internal/core/asset/README.md) |
| internal/core/audit | 安全相关操作审计（fire-and-forget 写入） | [README](../internal/core/audit/README.md) |
| internal/core/cdn | 用户可维护的 CDN 识别规则与不可变匹配器 | [README](../internal/core/cdn/README.md) |
| internal/core/fingerprint | 用户可维护的指纹规则库 | [README](../internal/core/fingerprint/README.md) |
| internal/core/user | 账号模型、角色、MCP 凭据持久化契约 | [README](../internal/core/user/README.md) |

### 能力契约与提取

| 包 | 一句话 | README |
|---|---|---|
| internal/capability | PD 无关的能力输入/输出契约（子域/解析/端口/TLS/爬取/漏洞/API） | [README](../internal/capability/README.md) |
| internal/extract | 端点/API 提取器注册表（OpenAPI/GraphQL/JS/HTML），纯 Go | [README](../internal/extract/README.md) |

### 扫描执行引擎（scanner）

| 包 | 一句话 | README |
|---|---|---|
| internal/scanner/model | Scan/Stage/Job/Observation 等核心数据模型 | [README](../internal/scanner/model/README.md) |
| internal/scanner/target | 目标解析、分类、规范化与去重（纯逻辑） | [README](../internal/scanner/target/README.md) |
| internal/scanner/policy | 四维 ScanPolicy 模型、预设与解析顺序 | [README](../internal/scanner/policy/README.md) |
| internal/scanner/pipeline | 能力注册表、转换器注册表与内置模板 | [README](../internal/scanner/pipeline/README.md) |
| internal/scanner/planner | 目标+策略+模板 → 具体扫描计划与阶段 DAG | [README](../internal/scanner/planner/README.md) |
| internal/scanner/scheduler | 扫描控制面状态机（依赖扇入/分批/反馈/生命周期） | [README](../internal/scanner/scheduler/README.md) |
| internal/scanner/queue | 基于持久 JobStore 的任务队列与租约回收 | [README](../internal/scanner/queue/README.md) |
| internal/scanner/worker | worker 池：租约、心跳、执行、完成/失败 | [README](../internal/scanner/worker/README.md) |
| internal/scanner/exec | 能力执行与 reducers 接线（Runner 注册） | [README](../internal/scanner/exec/README.md) |
| internal/scanner/reduce | 每能力 Reducer 注册表（结果 → 资产发现） | [README](../internal/scanner/reduce/README.md) |
| internal/scanner/merger | 所有发现的唯一入库路径（规范化/范围/upsert/观察） | [README](../internal/scanner/merger/README.md) |
| internal/scanner/cancel | 按 scan 索引的在途任务取消注册表 | [README](../internal/scanner/cancel/README.md) |
| internal/scanner/rate | 分层令牌桶限速（全局/扫描/组/主机） | [README](../internal/scanner/rate/README.md) |
| internal/scanner/count | 进程内共享计数器（阶段发现数） | [README](../internal/scanner/count/README.md) |

### 适配器（adapter，ProjectDiscovery 边界）

| 包 | 一句话 | README |
|---|---|---|
| internal/adapter | 适配器层总览与公共约定 | [README](../internal/adapter/README.md) |
| internal/adapter/adapterpool | 按 options 哈希复用重型 runner 的池 | [README](../internal/adapter/adapterpool/README.md) |
| internal/adapter/subfinder | 子域枚举 | [README](../internal/adapter/subfinder/README.md) |
| internal/adapter/dnsx | DNS 解析（含 bulkdns 加速） | [README](../internal/adapter/dnsx/README.md) |
| internal/adapter/alterx | 子域变异生成 | [README](../internal/adapter/alterx/README.md) |
| internal/adapter/naabu | 端口扫描 | [README](../internal/adapter/naabu/README.md) |
| internal/adapter/fingerprintx | 端口服务指纹 | [README](../internal/adapter/fingerprintx/README.md) |
| internal/adapter/httpx | HTTP 探测 | [README](../internal/adapter/httpx/README.md) |
| internal/adapter/tlsx | TLS 证书采集 | [README](../internal/adapter/tlsx/README.md) |
| internal/adapter/katana | Web 爬虫（standard 引擎，无 headless） | [README](../internal/adapter/katana/README.md) |
| internal/adapter/nuclei | 漏洞模板扫描（仅显式 vuln 策略） | [README](../internal/adapter/nuclei/README.md) |
| internal/adapter/apiextract | API/端点提取（OpenAPI/GraphQL） | [README](../internal/adapter/apiextract/README.md) |
| internal/adapter/httpfuzz | HTTP 目录 fuzz（内置字典） | [README](../internal/adapter/httpfuzz/README.md) |
| internal/adapter/mapcidr | CIDR 展开 | [README](../internal/adapter/mapcidr/README.md) |
| internal/adapter/asn | ASN 查询 | [README](../internal/adapter/asn/README.md) |
| internal/adapter/bulkdns | 批量 DNS（DoH 优先） | [README](../internal/adapter/bulkdns/README.md) |
| internal/adapter/dictionary | 内置字典管理 | [README](../internal/adapter/dictionary/README.md) |

### 业务服务与持久化

| 包 | 一句话 | README |
|---|---|---|
| internal/service | 业务编排唯一缝（扫描/项目/查询/画像/情报/策略/流水线/调度/通知/审计等） | [README](../internal/service/README.md) |
| internal/storage | SQLite 持久化实现（仓储、迁移、内存实现） | [README](../internal/storage/README.md) |
| internal/storage/mem | 内存实现（测试/最小运行） | [README](../internal/storage/mem/README.md) |
| internal/auth | 账号系统：argon2id 密码、JWT 会话、登录/用户管理 | [README](../internal/auth/README.md) |
| internal/notify | 外部通知渠道（Webhook/飞书/钉钉/企微/Server酱/Telegram） | [README](../internal/notify/README.md) |
| internal/recon | 固定、有界的侦察 recipe | [README](../internal/recon/README.md) |
| internal/discovery | 面向用户的资产发现策略目录 | [README](../internal/discovery/README.md) |
| internal/enrich/icp | 工信部 ICP 备案查询（滑块验证码、限速、12h 缓存） | [README](../internal/enrich/icp/README.md) |

### 入口面与可选 AI

| 包 | 一句话 | README |
|---|---|---|
| internal/api | REST 传输层（薄封装，无业务逻辑） | [README](../internal/api/README.md) |
| internal/mcp | MCP 传输层（/mcp/core 六工具 + /mcp 高级工具 + stdio） | [README](../internal/mcp/README.md) |
| internal/ai | 可选的、基于证据的暴露面分析（只读） | [README](../internal/ai/README.md) |
| internal/ai/einoadk | 内嵌 Eino ADK + OpenAI 兼容模型适配 | [README](../internal/ai/einoadk/README.md) |
| internal/webui | 内嵌 Vue 控制台静态资源与同源 SPA 服务 | [README](../internal/webui/README.md) |

### 工具

| 目录 | 一句话 | README |
|---|---|---|
| tools | 预留的开发/运维脚本目录（当前为空，仅 README） | [README](../tools/README.md) |
| bench | 基准测试目标与报告输出目录 | [README](../bench/README.md)（已有） |
| deploy | 部署说明 | [README](../deploy/README.md)（已有） |
