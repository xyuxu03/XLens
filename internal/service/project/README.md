# internal/service/project

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)。

## Summary

项目聚合：范围（域名/CIDR）、egress 策略、HTTP auth 材料、以及 `EnsureReconProject`（MCP/WPS 入口共用的确定性项目派生）。

## 依赖方向

本包只依赖 `internal/service/contract` 与领域包（`internal/core/**`、`internal/scanner/model` 等），**不得**反向依赖 `internal/service` 根包或其他 service 子包（`internal/arch/arch_test.go` 断言）。
