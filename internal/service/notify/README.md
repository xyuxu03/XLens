# internal/service/notify

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)。

## Summary

出站通知渠道 CRUD 与事件目录；扫描终态事件经此分发到 webhook/飞书/钉钉/企微/Server酱/Telegram。

## 依赖方向

本包只依赖 `internal/service/contract` 与领域包（`internal/core/**`、`internal/scanner/model` 等），**不得**反向依赖 `internal/service` 根包或其他 service 子包（`internal/arch/arch_test.go` 断言）。
