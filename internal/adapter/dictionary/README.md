# internal/adapter/dictionary — 平台字典注入层

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；仓库总览见 [README.md](../../../README.md)。
> 本包不实现新的能力契约，只包装 `capability.SubdomainGenerator` 与 `capability.WebFuzzer`；不得绕过底层适配器直接访问网络或存储。

## Summary

本包把「固定三类字典」（PostgreSQL 词条，见 `internal/service/rules`）注入扫描能力查询：爆破生成器在每次 `Generate` 时从 `WordlistSource` 取 `subdomain-brute` 词表，fuzzer 在每次 `Fuzz` 时取 `web-dir` 词表。它不决定字典内容、不缓存、不落盘 —— 词条管理（增删/导入/重置）全部在服务层完成。

对外符号：`WordlistSource`（`Words` / `Credentials`）、固定字典名常量（`DictionarySubdomainBrute` / `DictionaryWebDir` / `DictionaryWeakPassword`）、`NewGenerator(base, src)`、`NewFuzzer(base, src)`、`Fuzzer.Configured`。装配点是 `cmd/xlens` 的 `buildExecutors`（把 `rules.DictionaryService` 作为 `WordlistSource` 传入）。

## 文件清单

| 文件 | 职责 |
|---|---|
| dictionary.go | `WordlistSource` 接口、`Generator`/`Fuzzer` 词表注入包装 |
| brute.go | 纯 Go word×root 子域爆破生成器（与字典注入无关的底层实现） |

## 对外契约（Use this package）

`WordlistSource`：`Words(ctx, name) ([]string, error)` 返回一个词条字典的词表（空列表 = 字典为空，调用方自然跳过）；`Credentials(ctx, name) (usernames, passwords []string, err error)` 返回弱口令字典两类候选。`rules.DictionaryService` 直接实现该接口。

`(*Generator).Generate(ctx, q, emit)`：无条件用 `src.Words(ctx, "subdomain-brute")` 覆盖 `q.Words`；空字典时直接返回 nil（本阶段不产生候选，不报错），非空时调用底层 `Brute`。

`(*Fuzzer).Fuzz(ctx, q, emit)`：无条件用 `src.Words(ctx, "web-dir")` 覆盖 `q.Words`；空列表传给底层后由 httpfuzz 回退到内置种子词表。

`(*Fuzzer).Configured() bool`：若底层实现带 `Configured() bool`（当前 `httpfuzz.Adapter` 恒为 true），转发；否则返回 `base != nil`。

## 状态与生命周期

本包无状态：`Generator`/`Fuzzer` 只保存底层适配器与 `WordlistSource`。每次 job 都从服务层取词表（服务层有进程内缓存，写操作失效），因此控制台词条修改在下一个 job 生效，无需重启。

## 不变量

1. 数据库字典是唯一词表来源：调用方传入的 `q.Words` 总是被注入结果覆盖（不存在「显式词表优先」的文件覆盖语义）。
2. 字典为空不能让 job 失败：Generator 直接跳过本阶段；Fuzzer 交给底层默认词表兜底。
3. `WordlistSource` 的错误（数据库不可用等）必须向上传播，不能静默吞掉后跑一个空扫描。

## 依赖

- 出：`internal/capability`；标准库 `context`。
- 入：`cmd/xlens`（构造 `NewBrute`/`NewFuzzer` 并注入 `rules.DictionaryService`）。
- 红线：禁止 import `internal/api`、`internal/mcp`、`internal/service`。未发现违例（`WordlistSource` 是接口注入，包本身不 import 服务层）。

## 测试

`dictionary_test.go`：注入替换调用方词表、空字典跳过/回退、`WordlistSource` 错误传播、`Configured` 转发。底层 `Brute` 的展开语义由 `brute_test.go` 覆盖。

## 延伸阅读

- [../README.md](../README.md)：适配器层总览。
- [../httpfuzz/README.md](../httpfuzz/README.md)：fuzz 能力的底层实现与默认词表回退。
- [../../service/rules/README.md](../../service/rules/README.md)：字典目录与词条服务（`DictionaryService`）。
