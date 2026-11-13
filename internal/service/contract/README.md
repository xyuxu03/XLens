# internal/service/contract

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)。

## Summary

共享词汇（叶子包）：校验/未找到/冲突错误、分页信封 `Page`、`EmitStore` + `NewEmitFactory`、设置 KV 契约、按类型计数。所有 service 子包通过它共享类型，因此它不得 import 任何 service 子包。

## 依赖方向

本包只依赖 `internal/service/contract` 与领域包（`internal/core/**`、`internal/scanner/model` 等），**不得**反向依赖 `internal/service` 根包或其他 service 子包（`internal/arch/arch_test.go` 断言）。
