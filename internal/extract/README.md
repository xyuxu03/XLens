# internal/extract — 端点/API 提取器注册表

> 分层与依赖红线见 [docs/module-map.md](../../docs/module-map.md)；仓库总览见 [README.md](../../README.md)。
> 本包是纯 Go（无 PD）：只用 `net/http` 抓取、`golang.org/x/net/html` 解析、`golang.org/x/net/publicsuffix` 做同站判断，不 import 任何 `internal/...` 包。

## Summary

`extract` 实现 M6 端点/API 提取器注册表（架构 §9 / ADR 0004）：每个提取器输出统一的 `Candidate{Source, Confidence}`，经 `Merge` 合并去重后由上层 upsert 到 endpoint 表。内置 OpenAPI/Swagger、
GraphQL introspection、katana 记录、JS 静态分析、HTML 表单、JSON 响应 6 个提取器，另有 `RunSecrets`、
`RunDomains`、`DiscoverSiteRecords` 三个辅助入口。它不负责认证头/代理注入（由 `internal/adapter/apiextract`
的 transport 完成）、持久化（`merger`）和策略门控决策（调用方传入 `Gates`）。链路：adapter 把
`capability.ExtractQuery` 映射为 `Request`，调用本包后转回 `capability.ExtractCandidate`，由 reducer 落库。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| `extract.go` | 常量、`Param`/`Candidate`/`Form`/`Record`/`Request`/`Gates`、注册表、`Run`、`Merge`。 |
| `openapi.go` / `graphql.go` | OpenAPI spec 探测与 GraphQL introspection（后者默认门控关闭）。 |
| `katana.go` | `KatanaExtractor`（爬取记录）、`JSStaticExtractor`（fetch/axios/XHR/API 路径字面量）。 |
| `form.go` / `response.go` | HTML `<form>` 解析；JSON 响应记为 weak 候选。 |
| `site.go` | `DiscoverSiteRecords`：抓 live 根页，产出页面记录（含内联 JS）与脚本记录。 |
| `secrets.go` / `domains.go` | `RunSecrets` 挖 secret；`RunDomains` 挖子域候选。`secrets.go` 还是内置 secret 规则目录的**单一来源**（`SecretRuleSpec` + `BuiltInSecretRules`），`internal/capability/sensitive` 与 JS 挖掘共用同一份编译。 |

## 对外契约（Use this package）

### 执行：`Run(ctx, client *http.Client, req Request, gates Gates) []Candidate`

固定顺序 `openapi → graphql → katana → js → form → response`，`katana` 始终启用（记录已在本地）。
单个提取器的 error 被吞掉（不可达的 spec 不应杀死 stage），`ctx` 取消后停止调度；返回 `Merge` 结果，
无结果时是非 nil 空切片。`DefaultGates()` 为 `OpenAPI/JS/Forms/Response=true`、`GraphQL=false`。

`Request{Origins, Sites, Records}`：`Origins` 是探测 spec 的 webapp origin，`Sites` 是 live 根，`Records` 是爬取观察（页面记录可带 `InlineJS`，以页面 URL 为解析基准）。`DiscoverSiteRecords(ctx, client, sites, maxScripts)`
每站抓一次，产出 1 条页面记录 + 若干脚本记录；`maxScripts<=0` 用 `DefaultMaxScriptsPerSite`（50），内联 JS
上限 512 KiB。抓取 helper 固定 UA `xlens-endpoint-extractor`、4 MiB body 上限，4xx/5xx 视为失败；认证头由 adapter 注入。

### 注册表：`Register` / `ByName` / `Names`

`Extractor` 为 `Name() string` + `Extract(ctx, client, req, emit func(Candidate) error) error`。`init()` 注册
6 个内置实现，键等于 `Name()`（即 `Source*` 常量）；`ByName` 未知时返回 `(nil,false)`，`Names` 返回排序键。`Register` 只在 init 阶段使用，不保证运行期并发安全。

### 合并去重：`Merge(in []Candidate) []Candidate`

1. `Method` 去空白并大写，空值补 `GET`；`URL` 去空白，空或不含 `://` 的候选丢弃。
2. 去重前对绝对 URL 做保守 `canonicalizeURL`：scheme/host 小写、去 fragment、去默认 `80/443` 端口、空 path 归一为 `/`、query 按 key 排序但保留同 key 的值顺序与所有值；不删除参数、不折叠动态 ID、不把实际路径改成伪路由。userinfo 不进入输出（避免凭据泄漏），无法解析的 URL 保持原样。
3. 以 `(Method, canonical URL)` 去重。
4. 同键保留置信度更高者（`authoritative > candidate > weak`），合并参数（键为 `lower(In)+":"+lower(Name)`，先出现者优先），`From` 为空时继承被淘汰者；输出按 `URL`、再按 `Method` 排序。

`ConfidenceAuthoritative`/`ConfidenceCandidate`/`ConfidenceWeak` 与 `SourceOpenAPI`/`SourceGraphQL`/
`SourceKatana`/`SourceJS`/`SourceForm`/`SourceResponse`（另有未被注册的 `SourceManual`）是跨层词表；
storage 的 `endpoint.confidence` 会再次执行同一阶梯合并。

### 旁路入口与提取器要点

- `RunSecrets(ctx, client, req)`：对 JS 资产各抓一次，按 `(kind, value)` 去重，返回 `Secret{Kind, Value, From, Context}`（上下文截断 180 字符）。`RunDomains` 从内联 JS 与 JS 正文挖子域，
  只保留 ≥3 个 label 的主机名并过滤常见假阳性，结果经反馈边回到 resolve。
- OpenAPI 探测 `/openapi.json`、`/swagger.json`、`/swagger/v1/swagger.json`、`/api/openapi.json`、`/api/swagger.json`、`/v3/api-docs` 与 `/docs`、`/redoc`、`/api-docs`、`/swagger` 内嵌引用；每 origin
  命中首个 spec 即停，仅解析 `paths`，`servers[0].url` 作 base。
- GraphQL 把 query/mutation/subscription 类型名作为 body 参数；JS 解析 `fetch`/`axios.*`/`$.ajax`/`XHR.open` 与 API 路径字面量。相对引用仍以 JS 文件 origin 解析；显式 absolute HTTP(S) 引用按同站策略保留（精确 IP/localhost，或同一 eTLD+1 及其子域），真正的第三方/跨注册域丢弃；Form 优先用 `Record.Forms`，非 GET 参数 `In=body`；Response 只把 JSON
  记为 weak，顶层对象键（<32 个）作为 `In: "response"` 参数。

## 状态与生命周期

唯一包级状态是 `registry map[string]Extractor`，只在 `init()` 写入，此后只读；正则/路径表不可变。
本包不持有 goroutine、客户端（`*http.Client` 由调用方传入并负责超时/代理）或缓存。

## 不变量

1. **注册键等于 Source 常量**：`Name()` 必须返回 `Source*`，否则 `Run` 的固定顺序找不到它。
2. **`Run` 固定顺序、katana 常开**：顺序影响合并的“先出现者优先”；提取器错误不致命，只有 `ctx` 取消才提前结束。
3. **候选 URL 必须绝对**：`Merge` 丢弃不含 `://` 的候选；去重键是 `(Method, canonical URL)`，canonical 只做安全、幂等的等价收敛。
4. **置信度阶梯固定**：只有 openapi/graphql 可 authoritative，response 只能 weak。
5. **JS 同站保留、第三方丢弃、secret 原文不脱敏**：`mineJS` 对显式 absolute HTTP(S) 引用只保留同站（精确 IP/localhost 或同一 eTLD+1 及其子域）目标；`Secret.Value` 保留原始匹配，
   展示层用 `asset.MaskSecretValue`。

## 依赖

- 出：标准库 + `golang.org/x/net/html`、`golang.org/x/net/publicsuffix`（同站判断），无 `internal/...` 依赖；入：仅 `internal/adapter/apiextract`（生产路径）。
- 红线：不得 import ProjectDiscovery；保持纯 Go，不引入浏览器/PD 引擎。

## 失败模式与日志

本包不写日志。抓取失败/非 2xx/非 JSON/解析失败 → 跳过该源返回空结果；panic 不会被捕获（`Run` 只吞 error）；`ctx` 取消 → 各提取器返回 `ctx.Err()` 并停止调度。排查靠 `Candidate.Source`/`From` 与固定 UA。

## 测试

- `extract_test.go`：`httptest` 夹具含 OpenAPI、docs、JS bundle、表单、GraphQL、JSON API，验证提取与 `Merge`。
- `secrets_test.go` / `site_test.go`：secret 规则、去重、截断与页面/脚本/内联 JS 产出。`secrets_spec_test.go` 护栏共享目录（id 唯一、严重度合法、关键词小写、模式不匹配空串、编译结果与目录逐条一致；`ScoreSecret` 导出契约）。全部本地，无真实网络。

## 已知限制与技术债

- `SourceManual` 已声明但无实现；`merger` 另用字面量 `"manual"`，口径不一致（现状）。
- `Merge` 的 URL 规范化是保守的：不 clean `..` 路径、不折叠动态 ID、不合并不同 query 值；userinfo 会被丢弃。OpenAPI 只探测固定路径且每 origin 只取一个 spec。
- JS 同站策略按 eTLD+1 判断，因此同一注册域下的兄弟子域会被保留（即使命名像第三方）；IP/localhost 只做精确匹配。
- JS/表单/secret 均为启发式，存在误报，混淆代码召回有限；GraphQL 不展开字段级参数；抓取不做重试。

## 延伸阅读

- [internal/capability 能力契约](../capability/README.md)
- [internal/adapter/apiextract 适配器](../adapter/apiextract/README.md)
- [internal/core/asset 资产模型](../core/asset/README.md)
- [模块地图](../../docs/module-map.md)
