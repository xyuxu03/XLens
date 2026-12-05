# internal/service/rules

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)。

## Summary

规则库服务：策略（`PolicyService`）、指纹（`FingerprintService`）、误报抑制（`FalsePositiveService`）、CDN 规则（`CDNService`）、字典（`DictionaryService`，固定三类字典的 PostgreSQL 词条目录见 `dictionary_catalog.go`）、托管 nuclei 模板（`TemplateStore`）与内置种子（`SeedBuiltinRuleAssets`）。只依赖 `contract` 与领域包。自定义流水线服务已随可变 DAG 执行路径删除（内置模板目录 `catalog.go` 与转换器注册表保留）。

## 依赖方向

本包依赖 `internal/service/contract`、领域包（`internal/core/**`、`internal/scanner/model` 等）与 `internal/storage`（仅 `DictionaryService` 直接依赖 `storage.DictionaryRepo`，与 `service/sensitive` 的仓库注入方式一致），**不得**反向依赖 `internal/service` 根包或其他 service 子包（`internal/arch/arch_test.go` 断言）。

## 字典（固定三类，词条制）

`dictionary_catalog.go` 是唯一产品注册表：`subdomain-brute`（子域名爆破词条）、`web-dir`（Web 目录词条，种子为 fuzz-paths + cms-admin-paths + common-backup-files 合并去重）、`weak-password`（弱口令，用户名/密码两类候选）。操作者只能增删词条，不能新建字典。

`dictionary.go` 的 `DictionaryService` 基于 `storage.DictionaryRepo`：

- `Seed(ctx)`：boot 时对无 `dictionary_state` 行的字典灌入种子（modified=false）；已有状态行的字典绝不重播（操作者内容为准），种子缺失时不写状态行、下次 boot 仍会补种。`Reset` 显式重播种子。
- `List` / `Entries`：控制台卡片（词条计数、弱口令分用户名/密码计数、modified 标记）与词条分页（kind+value 搜索）。
- `Append` / `ImportAppend` / `Delete`：词条级增删（单条 ≤4096 字节、UTF-8、去空行/注释/NUL、每字典 ≤100000 条、`ON CONFLICT` 去重），写后置 modified=true 并失效进程内缓存。
- `Words` / `Credentials`：扫描器读路径（进程内缓存 `map[(name,kind)]`，任何写操作失效），`internal/adapter/dictionary` 经 `WordlistSource` 接口消费。

历史上「内置默认 + `<data>/dictionaries/<name>.txt` 文件覆盖」的 `DictionaryStore` 与 `ValidateDictionary` 全文替换语义已删除；`DictionaryLines` 仍用于导入解析。配置项 `adapters.brute.wordlist` / `adapters.fuzz.wordlist` 已随文件制一起删除。
