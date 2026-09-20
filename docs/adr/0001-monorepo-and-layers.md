# ADR 0001: 单仓库分层与依赖规则

日期: 2026-09-20
状态: 已接受

## 背景

XLens 是提供 REST 与 MCP 双入口的扫描平台，ProjectDiscovery 只是底层扫描引擎。
分层必须保证：PD 类型不泄漏出 adapter、入口只经 service、core 与能力契约保持纯净。

## 决策

1. 单 Go module（`github.com/xyuxu/xlens`）起步；边界稳定后可将
   `internal/scanner` 拆为独立模块供第三方嵌入。
2. 依赖方向由 golangci-lint depguard 编译期强制（`.golangci.yml`）:
   - `internal/core/**`、`internal/capability/**` 禁止 import `github.com/projectdiscovery/**`
   - `internal/api`、`internal/mcp` 只允许 import service（禁 adapter/core/storage）
   - `internal/service` 禁止 import adapter（经 capability 接口，组装在 cmd）
   - `internal/adapter/**` 禁止 import api/mcp/service
3. Repository 接口定义在消费侧（`internal/core/asset` 的 asset.Store、
   `internal/scanner/model` 的 model.Store），storage 包负责 PostgreSQL 实现；
   `internal/storage/mem` 提供内存实现供单测使用。
4. 配置 koanf（YAML + `XLENS_` 前缀 env 覆盖，`__` 映射嵌套），日志 slog。

## 实现取舍

- 仓储层采用手写 pgx 实现（schema 以 upsert 为主，手写 SQL 与 goose 迁移保持同源），
  不引入 sqlc 代码生成；查询复杂度上升后可再评估，接口不受影响。
- 集成测试采用 `XLENS_TEST_DSN` env 门控直连 Postgres（未设自动跳过），
  不拉入 testcontainers-go 重型依赖；后续可加。

## 后果

- 分层违规在 lint 阶段即被发现，PD 类型无法泄漏到 core
- 单 module 下构建简单；`go build ./...` 覆盖全部
