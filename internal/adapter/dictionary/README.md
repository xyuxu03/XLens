# internal/adapter/dictionary — 托管字典覆盖层

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；仓库总览见 [README.md](../../../README.md)。
> 本包不实现新的能力契约，只包装 `capability.SubdomainGenerator` 与 `capability.WebFuzzer`；不得绕过底层适配器直接访问网络或存储。

## Summary

本包在 job 开始时把“默认字典”替换成运行期可原子更新的托管字典文件：显式传给策略的词表永远优先，否则只有当调用方传的仍是平台默认值时，才用 `<data>/dictionaries/` 下的最新文件覆盖。它不决定默认词表内容（由 `internal/discovery` 与配置提供）、不做候选探测、不缓存文件。

对外符号：`NewGenerator(base, path, defaultWordlist)`、`Generator.Generate`、`NewFuzzer(base, path, defaultWordlist)`、`Fuzzer.Fuzz`、`Fuzzer.Configured`。装配点是 `cmd/xlens` 的 `buildExecutors`，把 `alterx.New(log)` 与 `httpfuzz.New(...)` 包一层后交给 `exec.Generate` / `exec.Fuzz`。

## 文件清单

| 文件 | 职责 |
|---|---|
| dictionary.go | `Generator`/`Fuzzer` 包装、默认值判定、词表文件读取与过滤 |

## 对外契约（Use this package）

`NewGenerator(base capability.SubdomainGenerator, path, defaultWordlist string) *Generator` 与 `NewFuzzer(base capability.WebFuzzer, path, defaultWordlist string) *Fuzzer`：`base` 为底层适配器；`path` 为托管词表文件；`defaultWordlist` 是“平台默认值”，用于判断调用方是否仍在使用默认词表。

`(*Generator).Generate(ctx, q, emit)`：把 `q.Words` 用逗号连接后与 `g.defaultWordlist` 比较；若相等且 `readWords(path)` 成功（至少一个有效词、无扫描错误），则把 `q.Words` 整个替换为文件内容，然后原样调用 `base.Generate`。比较是字符串等值，不是集合比较。

`(*Fuzzer).Fuzz(ctx, q, emit)`：当 `q.Wordlist == f.defaultWordlist` 且托管文件存在时，把 `q.Wordlist` 设为文件路径；`httpfuzz.LoadWordlist` 会识别“存在且非目录”的路径并读取。之后原样调用 `base.Fuzz`。

`(*Fuzzer).Configured() bool`：若底层实现带 `Configured() bool`（当前 `httpfuzz.Adapter` 恒为 true），转发；否则返回 `base != nil`。用于表达 fuzz 能力是否可用。

覆盖语义与降级：文件不存在、为空、只有注释或读取失败时，保持调用方原值（默认词表或显式词表）；不会报错，保证扫描可继续。`readWords` 使用 `bufio.Scanner`，单行上限 4096 字节，去空白、跳过空行与 `#` 注释，只有“至少一个词且 `scanner.Err() == nil`”才算成功。

超时、限速与代理：`capability.GeneratorQuery`/`FuzzQuery` 中的超时、限速、代理字段都原样透传给底层适配器，本包不修改、不感知。

## 状态与生命周期

本包无状态：`Generator`/`Fuzzer` 只保存底层适配器、路径与默认值字符串。每次调用都重新 `os.Open` 读取文件，因此运行期替换文件后下一次 job 立即生效，无需重启；没有缓存与监听。文件句柄在 `readWords` 内 defer 关闭。

## 不变量

1. 显式词表必须永远优先：只有等于 `defaultWordlist` 时才允许被托管文件替换，否则会覆盖用户的选择。
2. 文件读取失败必须静默回退到底层默认，不能把 job 标记为失败。
3. `Generator` 替换的是词列表，`Fuzzer` 替换的是路径字符串；两者不能互相套用（底层解析方式不同）。
4. `readWords` 的成功条件必须包含“至少一个词”，避免空文件把默认词表清空。

## 依赖

- 出：`internal/capability`；标准库 `bufio`、`os`、`strings`。
- 入：`cmd/xlens`（构造并包装 alterx/httpfuzz）、`internal/scanner/exec`（经能力接口间接使用）。
- 红线：禁止 import `internal/api`、`internal/mcp`、`internal/service`。未发现违例。

## 失败模式与日志

本包不记录日志。所有失败都是静默降级：文件缺失/不可读/为空 → 使用原词表；底层适配器的错误原样向上返回。排查时可先确认 `<data>/dictionaries/subdomain-brute.txt` 与 `file-fuzz.txt` 是否存在、首行是否是可识别的词而非注释。

## 测试

无直接测试。建议补：默认值命中时替换、显式词表不被覆盖、文件为空/仅注释时回退、`readWords` 的 4096 字节行边界与 `#` 过滤。

## 已知限制与技术债

- `Generator.Generate` 用逗号连接后的字符串与默认值比较；若默认值本身包含逗号且调用方重排了顺序，比较会失败并保留默认词表。当前 `cmd/xlens` 用 `strings.Join(bruteWords, ",")` 作为默认值，顺序一致，暂不触发。
- `Fuzzer.Configured` 在仓库内没有调用方（已用 grep 核对），当前是未被使用的导出方法。
- 每次 job 都重新读文件：字典很大（数万词）时会有重复 I/O；换来的是无需重启的热更新。
- 没有校验词表内容（如是否含路径分隔符）；`alterx` 会自行跳过含 `.`/`/` 的词，`httpfuzz` 的词表解析负责其余过滤。

## 延伸阅读

- [../README.md](../README.md)：适配器层总览。
- [../alterx/README.md](../alterx/README.md)：生成能力的底层实现。
- [../httpfuzz/README.md](../httpfuzz/README.md)：fuzz 能力的底层实现与词表读取。
- [../../../docs/module-map.md](../../../docs/module-map.md)：分层与依赖红线。
