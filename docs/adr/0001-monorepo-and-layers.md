# ADR 0001: 单仓库分层与依赖规则

日期: 2026-09-20
状态: 已接受

## 背景

XLens 是前后端分离的资产发现平台,后端需要封装 ProjectDiscovery 全家桶并对外提供 REST 与 MCP。
参考 `docs/architecture.md` §3:api/mcp → service → core ← adapter(依赖倒置)。

## 决策

1. 单 Go module(`github.com/xyuxu/xlens`)起步,目录骨架按 architecture.md §10。
   边界稳定后可将 `internal/core` 拆为独立模块 `xlens-core` 供第三方嵌入。
2. 依赖方向由 golangci-lint depguard 编译期强制:
   - `internal/core/**` 禁止 import `github.com/projectdiscovery/**`
   - `internal/api`、`internal/mcp` 只允许 import service(禁 adapter/core/storage)
   - `internal/service` 禁止 import adapter(经 capability 接口,组装在 cmd)
   - `internal/adapter/**` 禁止 import api/mcp/service
3. Repository 接口定义在 core(asset.Store、task.Store),storage 包负责实现;
   `internal/storage/mem` 提供内存实现供单测使用。
4. 配置 koanf(YAML + XLENS_ 前缀 env 覆盖,__ 映射嵌套),日志 slog。

## 偏离计划之处

`implementation-plan.md` M1.2 原定 sqlc 生成 repo。实际采用手写 pgx repo:
- schema 尚小(upsert 为主),手写 SQL 与 goose 迁移保持同源
- 避免在 CI/开发机引入 sqlc 代码生成工具链
- 若查询复杂度上升可再引入 sqlc,对 core 无影响(接口不变)

集成测试原定 testcontainers-go;实际先采用 `XLENS_TEST_DSN` env 门控直连 Postgres
(deploy/test 提供一次性容器),避免拉入重型测试依赖。testcontainers 可后续加。

## 后果

- 分层违规在 lint 阶段即被发现,PD 类型无法泄漏到 core
- 单 module 下构建简单;`go build ./...` 覆盖全部
