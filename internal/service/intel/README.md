# internal/service/intel

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)。

## Summary

资产与情报查询：`QueryService`（资产/端点/图谱）、`ProfileService`（按主体画像）、`IntelService`（目标卡片/排序 findings/高价值目标）、`DashboardService`（首页概览）。

## 依赖方向

本包只依赖 `internal/service/contract` 与领域包（`internal/core/**`、`internal/scanner/model` 等），**不得**反向依赖 `internal/service` 根包或其他 service 子包（`internal/arch/arch_test.go` 断言）。
