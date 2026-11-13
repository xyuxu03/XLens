# internal/service/scan

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)。

## Summary

扫描生命周期：`ScanService`（创建/估算/暂停恢复取消重试/结果/汇总/事件）、`ScanDiff`、报告渲染、截图服务，以及认证预检（`preflightAuth`）。

## 依赖方向

本包只依赖 `internal/service/contract` 与领域包（`internal/core/**`、`internal/scanner/model` 等），**不得**反向依赖 `internal/service` 根包或其他 service 子包（`internal/arch/arch_test.go` 断言）。
