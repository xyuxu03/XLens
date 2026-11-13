# internal/service/rules

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)。

## Summary

规则库服务：策略（`PolicyService`）、自定义流水线（`PipelineService`）、指纹（`FingerprintService`）、误报抑制（`FalsePositiveService`）、CDN 规则（`CDNService`）、字典（`DictionaryStore`）、托管 nuclei 模板（`TemplateStore`）与内置种子（`SeedBuiltinRuleAssets`）。只依赖 `contract` 与领域包。

## 依赖方向

本包只依赖 `internal/service/contract` 与领域包（`internal/core/**`、`internal/scanner/model` 等），**不得**反向依赖 `internal/service` 根包或其他 service 子包（`internal/arch/arch_test.go` 断言）。
