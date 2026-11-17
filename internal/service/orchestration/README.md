# internal/service/orchestration

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)。

## Summary

编排：`ScheduleService`（周期/一次性/监控调度，生产 SQLite 在创建扫描前 CAS claim）、`MonitorService`（相邻运行变更 diff）、`BatchService`（多目标扇出）、`Background`（统一根 Context、取消与 Wait）。依赖 `scan`。

## 依赖方向

本包只依赖 `internal/service/contract` 与领域包（`internal/core/**`、`internal/scanner/model` 等），**不得**反向依赖 `internal/service` 根包或其他 service 子包（`internal/arch/arch_test.go` 断言）。
