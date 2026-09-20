# XLens

面向 AI Agent 的 **Scanner Platform + Asset Intelligence Platform**。ProjectDiscovery 只是底层扫描引擎；XLens 提供批量扫描、策略控制、持久化任务队列、观测时间线与 REST/MCP 双入口。

```
Domain → Subdomain → IP → Port → Service → URL → Technology/Certificate/CDN/ASN
                 ▲                    │
                 └── TLS SAN 反哺 ←──┘
```

> **状态**：M0 地基、M1 Scanner Core、M2 执行面（队列/worker/限速/池化/速率注入/findings 回填）、M3 Scheduler（含 SAN 反馈回路）、M4 Service + REST + `serve` 全量组装已完成并经真实网络验收（REST 三条流程 + SSE + 生命周期）；按 [开发规划](docs/development-plan.md) M5–M7 推进。

## 文档

- [架构设计](docs/architecture.md)
- [开发规划](docs/development-plan.md)（里程碑 M1–M7）
- ADR：[0001 分层与依赖规则](docs/adr/0001-monorepo-and-layers.md) · [0002 CIDRTool 与反向边](docs/adr/0002-cidrtool-and-reversed-relations.md) · [0003 持久化队列](docs/adr/0003-scanner-core-persistent-queue.md) · [0004 强类型契约与展开预算](docs/adr/0004-typed-contracts-expansion-budget.md) · [0005 Observation/Policy/限速](docs/adr/0005-observation-policy-rate.md) · [0006 单能力/retry-rescan/WebApp/Phase2](docs/adr/0006-single-capability-retry-webapp.md)
- [开发环境](docs/dev-environment.md) · [部署](deploy/README.md)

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
- 集成测试需 Postgres：设置 `XLENS_TEST_DSN`，未设自动跳过
- 配置：`xlens.yaml`（从 `xlens.example.yaml` 复制）+ `XLENS_` 环境变量覆盖（`__` 映射嵌套）
