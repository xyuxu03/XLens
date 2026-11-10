# internal/adapter/alterx — 字典拼接与子域变异生成

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；仓库总览见 [README.md](../../../README.md)。
> `alterxlib.Options` 只在本包内部存在，对外只返回候选域名字符串。

## Summary

本包实现 `capability.SubdomainGenerator` 的 `Generate(ctx, GeneratorQuery, emit)`，做两件事：对每个“自身就是可注册根域”的样本，用词表拼出 `word.root`（ARL 风格的 `domain_brute`）；再对样本做 alterx 变异（permuation）作为有界增强。它不做 DNS 验证（resolve 阶段负责）、不负责去重入库、不决定词表内容（词表由 `dictionary` 覆盖层或 exec 传入）。

对外只有 `New(*slog.Logger) *Adapter` 与 `Generate`。主链路位置是 `exec.Generate(genAd, base)`；`genAd` 在 `cmd/xlens` 中被 `dictionary.NewGenerator` 包装，用于托管字典覆盖。

## 文件清单

| 文件 | 职责 |
|---|---|
| adapter.go | `Adapter`/`New`，字典展开、样本截断、alterx 变异与去重发射 |
| samples_test.go | `boundedPermutationSamples` 的截断与根域优先 |
| behavior_probe_test.go | 根域 + 词表、每根域字典预算、变异上限、样本子域行为 |

## 对外契约（Use this package）

`New(log *slog.Logger) *Adapter`：无 Config；`log == nil` 回退 `slog.Default()`；首次构造把 gologger 调到 Error。`Generate` 的 `capability.GeneratorQuery` 字段：

- `Samples []string`：已发现的子域样本。为空直接返回 `alterx requires sample subdomains`。
- `Words []string`：字典词。同时用于字典拼接与 alterx 的 `Payloads["word"]`。
- `Limit int`：字典预算；`<= 0` 时默认 `defaultLimit = 500000`。

字典阶段：只挑 `publicsuffix.EffectiveTLDPlusOne(s) == s` 的样本作为根域；按“词优先”外层循环发射 `w + "." + root`，因此多个根域会一起推进词表。`Limit` 是**每个根域**的词数上限，不是共享预算；含 `.` 或 `/` 的词被跳过。所有输出经 `seen` 去重。

变异阶段：`permutationLimit = min(q.Limit, maxPermutationLimit=5000)`；样本先经 `boundedPermutationSamples` 去重、小写、按 publicsuffix 分为根域与其它，分别排序后截断到 `maxPermutationSamples=64`（根域优先保留）。构造 `alterxlib.Options{Domains, Limit, Enrich: true}`，若词表非空则写入 `Payloads["word"]`；对 `mutator.Execute(ctx)` 的 channel 逐条去重发射，超过 `permutationLimit` 即停止。

超时、限速与代理：`capability.GeneratorQuery` 没有这三个字段，本包不做网络请求，也不感知代理；job 级超时由 exec 的 ctx 与 `rate` 控制器在调用前后施加。

返回与错误：`emit` 的错误立即向上返回；变异 channel 消费完后若 `ctx.Err() != nil` 返回 `ctx.Err()`。字典阶段产出可以与变异阶段重合，由 `seen` 合并。

## 状态与生命周期

本包无状态：`Adapter` 只保存 `*slog.Logger`。每次 `Generate` 的 `seen`、根域列表、alterx mutator 都是局部对象，方法返回即释放。gologger 级别由包级 `sync.Once` 设置一次。

## 不变量

1. 样本为空必须报错，不能返回空集合冒充成功。
2. 字典预算按根域计，不能退化成多根域共享，否则多根域扫描的字典覆盖会被腰斩。
3. 变异样本必须经 `boundedPermutationSamples` 截断，否则被动源的大量噪声会拖垮整次扫描。
4. 所有候选在发射前必须去重，且保持小写；下游 resolve 依赖稳定输入。

## 依赖

- 出：`internal/capability`；`github.com/projectdiscovery/alterx`、`gologger`、`golang.org/x/net/publicsuffix`。
- 入：`cmd/xlens`（构造并经 `dictionary.NewGenerator` 包装）、`internal/scanner/exec`（经 `capability.SubdomainGenerator`）。
- 红线：禁止 import `internal/api`、`internal/mcp`、`internal/service`。未发现违例。

## 失败模式与日志

- 无样本：返回错误，不记日志。
- alterx 初始化失败：返回 `create mutator: %w`。
- ctx 取消：channel 结束后返回 `ctx.Err()`；循环内部没有逐条检查 ctx，取消延迟取决于 alterx 关闭 channel 的速度。
- emit 失败：立即返回，不再继续生成。
- 本包没有 slog 调用；gologger 的报错被压到 Error。

## 测试

- `samples_test.go`：`TestBoundedPermutationSamples`，验证 64 条上限与根域排在前面。
- `behavior_probe_test.go`：`TestProbeBareRootWithWords`、`TestDictionaryLimitAppliesToEveryRoot`、`TestPermutationOutputIsBounded`、`TestProbeWithSampleSubdomains`，纯内存，无网络。

## 已知限制与技术债

- 变异上限硬编码为 5000，`q.Limit` 更大也不会放宽；若未来需要更深的变异，必须调整常量而不是配置。
- 字典阶段只处理“自身即可注册根域”的样本，像 `api.example.com` 这样的样本不会生成 `www.api.example.com`；这是刻意的取舍（避免爆炸），但会漏掉多级子域的词表爆破。
- `Generate` 无法感知 job 预算，长字典 + 大 Limit 时只能靠 exec 把调用切小或依赖 ctx。

## 延伸阅读

- [../README.md](../README.md)：适配器层总览。
- [../dictionary/README.md](../dictionary/README.md)：字典覆盖层如何替换 `Words`。
- [../dnsx/README.md](../dnsx/README.md)：生成结果的验证阶段。
- [../../../docs/module-map.md](../../../docs/module-map.md)：分层与依赖红线。
