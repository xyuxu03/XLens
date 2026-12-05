# internal/service/contract

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)。

## Summary

共享词汇（叶子包）：校验/未找到/冲突错误、分页信封 `Page`、`EmitStore` + `NewEmitFactory`、设置 KV 契约、按类型计数。所有 service 子包通过它共享类型，因此它不得 import 任何 service 子包。

`NewEmitFactory` 现在返回**带缓冲的作业级 emit**：发现先进入每作业缓冲（`emitter.go`），窗口 256 条或 1 秒先到先刷（`EmitBatchSize`/`EmitFlushInterval`），worker 在 Complete/Fail 前通过 `worker.EmitFlushRegistration` 注册的 flusher 强制 Flush；每条 flush = `merger.PrepareBatch` 校验合并 + storage `WriteFindingBatch` 单事务落库（无批写面的 store 自动顺序回放单条接口）。缓存的 emitter 支持并发 Emit/Flush（`-race` 钉住）、ctx 取消后由worker 的脱离式 flush 兜底、失败为粘性错误（绝不伪装 Complete），`AfterFunc` 窗口在 Flush/Discard 后即释放，无泄漏的 ticker goroutine。

## 依赖方向

本包只依赖 `internal/service/contract` 与领域包（`internal/core/**`、`internal/scanner/model` 等），**不得**反向依赖 `internal/service` 根包或其他 service 子包（`internal/arch/arch_test.go` 断言）。
