# internal/service/platform

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)。

## Summary

控制台与基础设施服务：审计记录（`AuditService`）、出站代理池（`ProxyService`）、新扫描默认值（`RuntimeConfigService`）、系统健康（`SystemService`）、富化凭据（`EnrichmentService`）、MIIT ICP 任务（`ICPTaskService`）、情报监控（`IntelMonitorService`）。只依赖 `contract` 与领域包。

## 依赖方向

本包只依赖 `internal/service/contract` 与领域包（`internal/core/**`、`internal/scanner/model` 等），**不得**反向依赖 `internal/service` 根包或其他 service 子包（`internal/arch/arch_test.go` 断言）。
