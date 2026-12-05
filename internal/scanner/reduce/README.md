# internal/scanner/reduce — 每能力 Reducer 注册表

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；仓库总览见 [README.md](../../../README.md)。
> Reducer 必须是纯函数：同样的能力结果必须产出同样的 `asset.Finding`，不得读时间、网络、存储或全局可变状态（`Set*` 注入的匹配器除外）。

## Summary

reduce 是 Contract / Converter / Reducer 三个类型化接缝中的第三个：把 `capability` 包的能力结果值映射成零到多条 `asset.Finding`。它按能力名注册 Reducer，exec 的 sink 通过 `For(capabilityName)` 取用。Reducer 负责资产类型选择、值规范化提示、属性整理与关系边（如 `subdomain_of`、`resolves_to`、`belongs_to`、`has_vuln`），但不负责范围判定、去重入库或观察记录——那些在 merger。它明确不调用任何能力、不访问存储、不依赖 ProjectDiscovery。对外最重要的是 `Register`、`For`、`Reducer` 以及各能力导出函数。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| reduce.go | 注册表与 `SetTechnologyMatcher`/`SetCDNMatcher`，以及 `Subdomain`/`DomainExtract`/`Resolve`/`Port`/`HTTP`/`TLS`/`Fingerprint` |
| reduce_more.go | `Crawl`/`Vuln`/`ASN`/`APIExtract`/`Secret`/`Fuzz` 及对应注册 |

## 对外契约（Use this package）

- `type Reducer func(result any) []asset.Finding`；`Register(capabilityName string, r Reducer)` 写入包级 map；`For(capabilityName string) (Reducer, bool)` 查询。两者设计为 `init` 阶段一次性使用，map 无锁。
- 注册的能力名与 exec 的 sink 调用一一对应：`subdomain`、`resolve`、`port_scan`、`http_probe`、`tls_inspect`、`service_fingerprint`、`crawl`、`vuln_scan`、`asn_resolve`、`generate`（有意返回 nil，候选需经 resolve 验证）、`api_extract`、`secret_extract`、`domain_extract`、`fuzz`、`takeover`、`url_history`、`sensitive_scan`、`page_fetch`。
- `SetTechnologyMatcher(fn func(map[string]any) []string)`：把用户指纹规则库接入 `HTTP` reducer，命中项与内建技术识别合并去重。`SetCDNMatcher(matcher cdn.MatchFunc)`：把用户 CDN 快照接入 `Resolve` 与 `HTTP`，作为内建检测的补充/兜底。二者必须在并发扫描开始前完成。
- 导出 reducer 函数各自处理一种结果类型：`Resolve` 丢弃通配符与无答案名称；`HTTP` 处理重定向归因、从 A/AAAA 推导 service、技术/CDN 资产；`Port`/`Fingerprint` 生成 `Reversed` 的 `listens_on` 边；`Vuln` 生成 `template@host` 键与 `has_vuln` 反向边；`Fuzz`/`APIExtract` 产出 candidate 置信度的 Endpoint。

## 状态与生命周期

包级状态只有注册表 map、`techMatcher` 函数值和带 `sync.RWMutex` 的 `customCDNMatcher`。没有 goroutine、定时器或文件。注册在 `init` 中完成；`SetTechnologyMatcher`/`SetCDNMatcher` 由 `cmd/xlens` 在启动装配阶段调用一次。匹配器读取使用 RLock，写入使用 Lock；`techMatcher` 本身无锁。

## 不变量

1. Reducer 必须是纯函数：输出只由输入结果与注入的匹配器决定；引入时间戳或网络调用会让重放/测试不可复现。
2. 资产值必须在自身能力域内归一（小写、去空白、缺省协议补全），后续 merger 会再做权威规范化；Reducer 不做范围判断。
3. 终态能力（`service_fingerprint`）不产生阶段输出记录，但必须产生 Finding；`generate` 相反，只产生阶段输出、不产生 Finding。
4. `Reversed` 边只用于语义方向与主体相反的关系（`ip listens_on port/service`、`subject has_vuln vulnerability`），不可随意翻转。
5. 注册缺失即配置错误：exec 的 sink 在 `For` 返回 false 时直接报错，不能静默跳过该能力。

## 依赖

- 出：`internal/capability`（结果类型）、`internal/core/asset`（Finding/Type/Relation）、`internal/core/cdn`（`MatchFunc`）。
- 入：`internal/scanner/exec`（sink 取 Reducer）、`cmd/xlens`（注入指纹与 CDN 匹配器）。
- 红线：本包不得 import ProjectDiscovery 或存储；当前非测试源码已满足。

## 失败模式与日志

本包不记日志。异常输入通过返回 nil 切片表达（空 URL、缺 IP/端口、空指纹等），由调用方视为“该结果无资产”。类型断言失败会 panic（`result.(capability.X)`），因此 exec 必须保证能力名与结果类型匹配。

## 测试

- `reduce_test.go`：各 reducer 的正常路径、HTTP 重定向归因/端口推导/响应头、注册表查找。
- `cdn_test.go`：用户 CDN 匹配与内建优先级。均不依赖网络。

## 已知限制与技术债

- 注册表 map 与 `techMatcher` 无并发保护；只在启动期注入是隐式约定，运行期动态注册会引入数据竞争。
- Reducer 使用类型断言而非安全断言，能力实现返回错误类型会 panic；exec 侧的 panic 恢复只能兜底到作业失败。
- `DomainExtract` 与 `Subdomain` 逻辑高度相似，尚未合并。

## 延伸阅读

- [../exec/README.md](../exec/README.md)、[../merger/README.md](../merger/README.md)、[../../core/asset/README.md](../../core/asset/README.md)
- [../../../docs/module-map.md](../../../docs/module-map.md)
