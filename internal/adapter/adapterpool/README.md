# internal/adapter/adapterpool — 按 options 哈希复用重型 runner

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；仓库总览见 [README.md](../../../README.md)。
> 泛型 `Item[T]` 会把调用方传入的类型原样带出；使用方必须保证 `T` 只在适配器内部存在，不能把 PD 类型经池子泄漏到能力层。

## Summary

`adapterpool` 提供一个极小的、按 options 哈希分桶的泛型对象池：重型引擎（nuclei 引擎、dnsx client、tlsx service、subfinder runner）按“构造它们的选项”分池，同一 job 独占一个实例，不同 job 之间复用相同选项的实例。它不负责并发调度、不负责实例淘汰，也不理解任何 PD 类型。

对外只有三个符号：`Pool[T]`、`Item[T]`、`New[T]()`。当前使用方是 `internal/adapter/subfinder`（`*subRunner`）、`internal/adapter/dnsx`（`*dnsxlib.DNSX`）和 `internal/adapter/tlsx`（`*tlsx.Service`）。

## 文件清单

| 文件 | 职责 |
|---|---|
| pool.go | `Pool[T]` 的 `Acquire`/`Release` 与按 key 懒创建的 `sync.Pool` 分桶 |

## 对外契约（Use this package）

| 入口 | 语义 |
|---|---|
| `New[T]() *Pool[T]` | 创建空池；内部 `pools map[string]*sync.Pool` 初始为空，桶在首次访问时懒创建。 |
| `(*Pool[T]).Acquire(key string, build func() (T, error)) (Item[T], error)` | 从 `key` 对应桶取一个实例；桶空时同步调用 `build`。`build` 返回错误时返回零值 `Item` 与该错误。取出的实例从池中移除，调用方独占。 |
| `(*Pool[T]).Release(it Item[T])` | `it.Key == ""` 时直接返回（零值 Item 的释放是 no-op）；否则把实例放回 `it.Key` 自己的桶。 |

并发安全：`pools` 的读写由内部 `sync.Mutex` 保护，单个 `sync.Pool` 本身并发安全。`Acquire` 返回的实例在 `Release` 前属于调用方，池子不提供借用计数或超时回收。

使用约定（由调用方保证）：

- `key` 必须包含所有会改变引擎构造结果的选项。现有拼接方式：dnsx 为 `strings.Join(resolvers, ",") + "|" + strings.Join(types, ",") + "|" + timeout.String()`；subfinder 为 `strings.Join(sources, ",") + "|" + q.Timeout.String() + "|" + proxy`。
- 借出实例后若需要替换回调（subfinder 的 `ResultCallback`），必须相信“独占”这一前提；适配器通过 `defer Release(item)` 归还。
- 池化实例跨 job 复用，`build` 之外的可变状态（比如已缓存的运行时统计）会延续到下一个 job；需要每 job 归零的字段应在借出后显式重置（dnsx 的 client 是无状态的，未做重置）。

## 状态与生命周期

池的生命周期与持有它的 `Adapter` 相同，由 `cmd/xlens` 创建、随进程结束。桶内实例没有关闭钩子：`dnsxlib.DNSX` 与 `tlsx.Service` 没有显式 Close，subfinder runner 也没有被 `Close`，依赖 GC 回收。`sync.Pool` 会在 GC 时丢弃空闲项，因此池子不是强引用缓存。

## 不变量

1. `Acquire` 与 `Release` 必须成对；未 `Release` 的实例只是失去复用机会，不会阻塞其他 job（桶里没有它会重新 `build`），因此泄漏只影响性能。
2. `Release` 只能归还本池借出的 `Item`，且 `Key` 必须保留 `Acquire` 时写入的值；修改 `Key` 会把实例放进错误的分桶，后续同 key 的 job 会拿到选项不匹配的 runner。
3. `build` 不得返回 `(nil, nil)`；调用方会解引用 `Val`。

## 依赖

- 出：仅标准库 `sync`。
- 入：`internal/adapter/subfinder`、`internal/adapter/dnsx`、`internal/adapter/tlsx`。
- 红线：无跨层依赖；`adapter-no-upper` 规则不涉及本包。

## 失败模式与日志

本包不记录日志。唯一失败路径是 `Acquire` 中 `build` 返回错误，错误原样上抛，由适配器包装成 `create xxx runner: %w`。池子本身没有重试或降级逻辑。

## 测试

无直接测试。建议补：同 key 命中复用、不同 key 隔离、`build` 错误上抛、零值 `Item` 释放为 no-op。

## 已知限制与技术债

- `Item` 的注释称“过期条目（构造哈希与请求不同）会被丢弃”，但 `Release` 实际只按 `it.Key` 放回自己的桶，没有过期判断。当前 hash 只由 key 决定，不会出现过期；注释与实现不一致，建议改注释或补校验。
- 没有最大容量或空闲淘汰策略，完全依赖 `sync.Pool` 的 GC 行为；key 空间若被用户输入放大（例如每 job 不同的 resolver 顺序），会不断新建实例。现有调用方都对选项做了稳定拼接，暂未放大。

## 延伸阅读

- [../README.md](../README.md)：适配器层总览。
- [../subfinder/README.md](../subfinder/README.md)：runner 独占与回调替换的实例。
- [../dnsx/README.md](../dnsx/README.md)：client 池与 bulk 加速器的交互。
- [../../../docs/module-map.md](../../../docs/module-map.md)：分层与依赖红线。
