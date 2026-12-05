# internal/capability/sensitive — 敏感信息检测核心（独立引擎，纯检测实现）

> 纯 Go、无 CGO（随 `CGO_ENABLED=0` 静态构建）；不访问存储、不决定人工 triage
> 状态、不发任何网络请求。为后续 PostgreSQL finding 状态表、正文查询与
> ResultWorkbench 提供一个稳定的核心契约。按 arch 分层它属于 capability 域的
> **纯检测实现**（service 可直接消费）；页面抓取等网络 I/O 边界仍在
> `internal/adapter` 与 exec 执行器侧，移动前后不变。

## Summary

`internal/capability/sensitive` 把一个响应正文（`Body{URL, Data, ContentType}`）转成
**有界、去重后的 secret findings + 按源错误**（`ScanResult{Findings, Errors}`）：

```
Engine := NewEngine(Config{CustomRules, DisableRules, DisablePrefilter, Limits})
res    := Engine.Scan(ctx, Body{URL, Data, ContentType})
```

三条主线：

1. **规则统一源**：内置规则只在一个地方定义 —— `internal/extract` 的
   `SecretRuleSpec` 目录。`extract.mineSecrets / RunSecrets`（JS secret 挖掘）与
   本引擎都从该目录编译，两边永不漂移；规则缺失 fixture 或空模式匹配在
   `internal/extract/secrets_spec_test.go` / 本包 `prefilter_test.go` 有护栏。
2. **关键词预筛**：Aho-Corasick（`cloudflare/ahocorasick`，平台已有直接依赖）
   对小写化窗口跑一遍所有关键词，只执行命中关键词的规则 + 无关键词规则
   （显式 full-scan 路径）。预筛是严格超集过滤器（关键词与窗口都折叠小写），
   因此**不可能改变召回**；`Config.DisablePrefilter` 是 A/B 对照开关，
   `TestPrefilterRecallParity` 逐 token 断言两路一致（该测试曾真实抓出
   `jwt` 关键词写错导致的召回丢失）。
3. **PDF**：`ledongthuc/pdf`（纯 Go、零传递依赖、BSD 策略）。声明 Content-Type、
   `.pdf` 扩展名、`%PDF-` magic 三信号任一命中即走 PDF 路径；文件大小、提取
   文本量、页间 ctx 取消都有界；解析失败返回明确的 `pdf` 源错误
   —— 绝不当作空正文。HTML/JS 走同一条普通文本路径。

## TruffleHog 状态：**未集成**（诚实边界）

上游 `github.com/trufflesecurity/trufflehog/v3` **没有被引入**，三个原因写在
`doc.go`：AGPL-3.0 许可不允许链入本产品；其依赖树与本包"有界依赖 + 静态构建"
约束冲突；其验证流程会把候选 secret 发往第三方端点（本引擎零外联，未来任何
验证能力都必须显式选入且默认关闭）。本包提供的是它未来接入所需的缝隙
（按源分组规则、关键词驱动的预筛分发、按源错误）以及
`LoadYAMLDetectors`：可解析 TruffleHog 风格 custom-detector YAML
（`name/keywords/regex.secret`；`verify` 读入但永不执行），现有 detector 文件
可直接移植。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| doc.go | 包契约与 TruffleHog 未集成声明 |
| sensitive.go | 公开类型：`Body`/`Finding`/`ScanResult`/severity、`Redact`、`ContentHash`/`EvidenceHash` |
| rule.go | `RuleSpec` 及其严格校验（id/名称/模式/分组/关键词/严重度）、内置目录投影 |
| engine.go | `Config`/`Limits`（含硬上限校验）、不可变 `Engine` 快照装配 |
| scan.go | `Scan`：分窗 + overlap、预筛选择、匹配提取、(rule, secret) 去重、脱敏 finalize |
| pdf.go | PDF 三信号探测、二进制跳过、页级抽取与文本上限 |
| yaml.go | TruffleHog 风格 custom-detector YAML 严格解析 |
| *_test.go | 覆盖见下 |

## 公开 API

- `NewEngine(Config) (*Engine, error)`：失败要么完整要么报错，绝不返回半编译引擎。`validateLimits` 要求 `chunk_overlap >= max_match_bytes`（引擎会保留的任意长度 token 跨窗必可检），并保持 `chunk_overlap < chunk_bytes/2` 的窗口合理边界。
- 默认 `Limits`：256 KiB 窗口 + **4096 字节 overlap**（高于 max_match_bytes 512 八倍，>512B 的 JWT 级 token 跨窗边界不再漏检），findings 上限 10000、正文 8 MiB、上下文 180 字节。**不承诺无限长 token**：检测上限是 `chunk_overlap`（≤ 它的跨窗 token 必定命中且仅命中一次；> 它的跨窗 token 可能漏检），保留值另受 `max_match_bytes` 截断——这是文档化的明确上限，不是 bug。
- `(*Engine).Scan(ctx, Body) ScanResult`：幂等快照、并发安全（`-race` 测试钉住）。
- `(*Engine).Rules() []RuleInfo`、`(*Engine).EffectiveLimits() Limits`：只读管理视图。
- `Finding`：原始匹配**不导出、不进 JSON**；受信内部方经 `SecretValue()` 取原文，
  展示一律 `Redacted`/`Context`（两者已脱敏，`TestFindingsNeverLeakRawSecrets` 钉住）。
- `Redact`（复用平台 `asset.MaskSecretValue` 策略）、`ContentHash`（正文去重
  helper）、`EvidenceHash`（(rule, secret) 稳定证据哈希，跨扫描一致，
  供未来 finding 状态表按证据去重而不回放原文）。
- `LoadYAMLDetectors`：多文档 YAML、未知字段拒绝、严重度/模式在装载期校验。

## 不变量

1. 所有内置/自定义规则为 Go RE2 —— 线性时间，用户可控模式不会造成灾难性回溯；
   能匹配空串的模式在装载期拒绝。
2. 预筛只减正则工作量，不减命中集合（超集语义 + 逐规则 fixture 护栏）。
3. 每个维度有界：正文、窗口/重叠、规则数、模式长度、单匹配、上下文、
   findings 总数、PDF 文件与本文本，越界即配置错误或明确错误，
   不存在静默截断健康扫描的情况。
4. `Scan` 尊重 ctx 取消；被取消的扫描带着已收集结果与 `context` 源错误返回。
5. 日志/错误只含规则 id、尺寸、页码 —— 绝不含匹配内容。

## 测试

- `engine_test.go`：内置命中/不泄漏（含 JSON 序列化）、自定义规则启停与严重度、
  严格校验（重复/碰撞/坏模式/空串匹配/分组越界/坏严重度/规则上限/未知禁用）、
  跨窗边界、预筛与 full-scan 召回逐一致、大小写策略、无关键词规则的 full-scan
  路径、原始值与上下文截断、findings 上限、并发 -race、去重与跨扫描证据稳定。
- `prefilter_test.go`：18 条内置规则逐一 fixture（缺 fixture 即失败），
  预筛必须选中且正则必须命中；无关键词窗口零命中。
- `pdf_test.go`：确定性构造的最小合法 PDF（含正确 xref）、三信号探测、
  损坏 PDF 明确报错且不泄正文、文件/文本上限、ctx 取消、二进制跳过、
  正文大小上限、取消前置扫描。
- `yaml_test.go`：多文档、TruffleHog verify 读入不执行、默认值、装载期校验错误。
- `internal/extract/secrets_spec_test.go`：共享目录完整性护栏（排序唯一 id、
  严重度合法、关键词小写、模式不匹配空串、编译器与目录逐条一致）。

全部本地运行（httptest/内存数据）；无真实目标、无真实验证服务、无网络 IO。
