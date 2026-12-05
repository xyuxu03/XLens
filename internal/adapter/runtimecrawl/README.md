# internal/adapter/runtimecrawl — 运行时（真浏览器）爬虫

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；仓库总览见 [README.md](../../../README.md)。
> 本包是 go-rod/CDP 边界：`proto.*`、`rod.*` 不得越过本包；不得 import `internal/api`、`internal/mcp`、`internal/service`。
> 已通过固定 `runtime_crawl` capability / pipeline 接入主扫描链：`exec.RuntimeCrawl` 复用 typed crawl reducer 与 merger，Observation 使用独立的 `runtime_crawl` 能力名。

## Summary

本包实现 `capability.WebCrawler`（`New(Config, log)` + `Crawl(ctx, CrawlQuery, emit)`），与 katana（standard `net/http` 引擎）互补：它驱动**本地 Chrome/Chromium**（CDP，go-rod）真实执行页面脚本，观察应用运行时实际发出的 Document/fetch/XHR/脚本请求，抽取渲染后 DOM（含 shadow root）中的同源链接、前端路由与表单，并执行**有界、确定性、安全过滤**的菜单/tab 点击。每次 `Crawl` 启动并释放一个一次性 Chrome 实例（临时 user-data-dir、Leakless 兜底）。

输出统一为 `capability.CrawlResult{URL, Method, Tag, Source, StatusCode, Forms}`，`Source` 恒为 `runtime`（reducer 侧后续可按该稳定值识别；细分来源由 `Tag` 携带：`document|xhr|fetch|script|dom|form|route|popup`）。

**安全姿态（都是硬承诺，不是配置项）**：
- 不读取、不输出、不记录：响应正文、请求/响应头值（含 Cookie 与 Authorization）、localStorage、请求体（只在 Fetch 暂停窗口为去重键提取 form-urlencoded/顶级 JSON 的参数**名**，随即丢弃）。
- 不提交任何表单（`q.AutomaticFormFill` 被**忽略并记 Debug**，v1 永不提交）。
- 不点击危险元素（logout/delete/remove/destroy/注销/重置……，正文+属性值+URL 三路匹配），不导航危险 URL。
- 不执行任意 JS：不注入任何自定义脚本；DOM 抽取用 `DOMGetDocument`（pierce），点击用 `DOMScrollIntoViewIfNeeded`+`DOMGetContentQuads`+`Input.dispatchMouseEvent`（绕过 rod 高层 Element API 的 Eval 路径）；rod 内部库固定 helper 除外（与 httpx screenshot 同一姿态）。
- 不使用 `--disable-web-security`、stealth、MITM、录制回放；`--ignore-certificate-errors` 也不加。
- 出站仅按 `q.Proxy`（http/https/socks5，经 `netx.Validate` 校验）走 Chrome `--proxy-server`；本包不是出口防护层（那是 exec/guard-proxy 的职责），但三层 scope 控制见下。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| adapter.go | `New`/`Crawl`：预算解析、访问循环、emit（第三层检查）、统计 |
| scope.go | `parseScope`/`normalizeURL`/`resolveURL`：根校验、可注册域、OutOfScope 正则、URL 规范化（路由类保留 fragment） |
| dedup.go | `pathTemplate`（数字/UUID/长 hex → 内部 token）、参数名集合、`dedupKey`（method+host+路径模板+排序参数键+tag）、`seenStore` |
| interact.go | 危险词过滤（点击文本/属性与导航 URL 共用）、安全点击意图判定（role/tab/menu token/同页 hash 锚/summary） |
| dom.go | `extractDOM`：迭代式 DFS 走 `proto.DOMNode`（children/shadow roots/pseudo/template content；iframe 跳过），链接、表单、点击候选 |
| browser.go | Chrome 启动/释放、`FetchEnable` 请求阶段门（第二层）、Network 观察、网络空闲、访问与交互循环、popup/dialog 处理、emit 候选汇总 |
| adapter_test.go / scope_test.go / dedup_test.go / interact_test.go | 纯单测：URL 归一化/scope/门、去重键与合并、危险过滤、DOM 抽取（shadow/template/表单/边界） |
| browser_test.go | 真浏览器集成（httptest SPA + 127.0.0.2 跨域 CDN；无 Chrome 时显式 skip；不装浏览器、不碰公网） |

## 对外契约（Use this package）

### Config（零值取保守默认）

`ChromePath`（空则 `launcher.LookPath()`，找不到即显式报错；**绝不下载浏览器**）、`MaxDepth`（默认 2，查询只能调低）、`MaxPages`（默认 12）、`MaxResults`（默认 200）、`MaxInteractions`（总点击预算，默认 10）、`MaxClicksPerPage`（默认 3）、`MaxSimilar`（同键相似请求合并告警阈值，默认 8）、`PageTimeout`（单页访问上限，默认 20s）、`ClickTimeout`（单次点击空闲等待，默认 5s）、`NetworkIdle`（静默窗口，默认 1.5s）、`TotalTimeout`（`q.Timeout==0` 时的总预算，默认 180s）。

没有（也拒绝有）能削弱安全姿态的开关：不允许自定义 Chrome 命令行参数。

### CrawlQuery 映射

- `Root`：先校验（http/https、无 userinfo、无 `*{}` 模板字符）再启动浏览器；坏根/坏 OutOfScope 正则在启动 Chrome **之前**就显式返回错误。
- `MaxPages`/`MaxResults`：`firstPositive`（查询优先，回退配置默认）。
- `Depth`：只能压低于 `cfg.MaxDepth`，不能抬高（保守上限）。
- `Timeout`→总预算 context；`RateLimit`→页间延迟 `1s/rate`；emit 错误、ctx 取消都在访问间被即时感知。
- `Proxy`：`netx.Validate` 后交给 Chrome；非法值显式报错。
- `Headers`：User-Agent 走协议级 override，其余 `SetExtraHeaders`（认证爬取；值永不入日志）。
- `FormExtraction`：关则不抽取表单；其余 `KnownFiles`/`ScrapeJSResponses`/`JSLuice`/`MaxBodyBytes`/`AutomaticFormFill` 在 v1 明确忽略（README 记录；运行期对 AFF 记 Debug）。

### 三层 scope 控制（同一 `scope` 值派生）

1. **入队前**：DOM/路由/popup 候选 → `normalizeURL` + `sc.allow`（默认根的可注册域及其子域，任意端口；IP 根按字面精确匹配）+ `dangerousURL`（路径+query 危险词，禁止导航；URL 仍作为被动观察 emit——知道表面存在是侦察情报，真正压制交给 OutOfScope）。
2. **浏览器请求前**（CDP `FetchEnable`，Request 阶段，`URLPattern:"*"`）：非 http(s)（`data:`/`file:`/`ws:`/内部页）与命中 OutOfScope 的请求 `FetchFailRequest` 直接失败；跨域 CDN 资源**放行**（页面需要它们工作），只计数为诊断。
3. **emit 前**：再次 `normalizeForTag`（routing 类保留 fragment，资产类剥 fragment、去 userinfo、小写 scheme/host、空路径补 `/`）+ `sc.allow` + 门拦截名单复核 + `dedupKey` 合并。

去重键 = `scheme|METHOD|host[:port]|路径模板|排序后参数名(query)|排序后参数名(body)|tag`。数字/UUID/长 hex（≥16）路径段仅**内部**坍缩为 token：输出的是**首个实际观测 URL**（`seenStore.claim` 返回首见代表值；后台变更的参数值只累计 `similar_merged`，越过 `MaxSimilar` 时以无值键记一次 Debug）。页面导航与 emit 通过**两个** seenStore、同键函数去重：文档请求的 GET 键与入队访问键互不挤兑。

### 访问循环（串行、确定性）

导航 → `startVisit`（清空 inflight 窗口：缓存/bfcache 丢失 `loadingFinished` 的旧请求不作数）→ 网络空闲（`inflight==0` 持续 `NetworkIdle`，或无任何网络事件的保守回退 `max(3×idle, 3s)`，两者以 `PageTimeout` 为硬上限）→ 一次 `DOMGetDocument` 快照喂交互与抽取 → 点击批（按 backendNodeID 升序；每击后等空闲；hash 路由同文档不回滚；**整页导航则记录、回滚、结束本页批次**——文档交换后节点 id 必然失效）→ flush 网络观察 → 候选内去重（同 URL+method 取信息最富者：document > xhr/fetch > script/form > route > popup > dom）→ 表单挂到渲染页 document 记录（必要时合成，状态取同 URL 观测）→ 定序 emit → 入队扩展。

popup（window.open/target=_blank）：URL 记为 `popup` 观察并立即关闭 target（无可关前不能阻止弹窗一次性加载，README 视为已知残留）。`alert/confirm` 自动接受（与 httpx 相同），下载一律 denied。

## 状态与生命周期

`Adapter` 仅持配置与 logger。每次 `Crawl`：`parseScope` → 启动 Chrome（临时 user-data-dir）→ defer `shutdown()`（FetchDisable → page.Close → browser.Close → 删临时目录）——无论成功、emit 错误、ctx 取消还是 panic 恢复路径，Chrome 都经这一条释放路径；rod browser 不绑定可取消 ctx（避免取消后 close 失效泄漏进程），Leakless 兜底防孤儿进程。

## 不变量

1. `seenEmits.claim` 每键只放行首见 URL；任何相似变体都不会产生第二条同键 emit；参数值绝不进入键，也绝不进入日志。
2. 表单永不提交、从未被填写；`Forms` 是被动元数据；表单 action 端点若含危险词则不作为独立端点 emit（仍保留在页 document 的 Forms 里）。
3. 危险 URL 可以被 emit（被动表面），但浏览器绝不去导航；危险元素绝不被点击。
4. emit 错误直接返回（`runtimecrawl: emit: %w`），不吞不藏；根访问失败显式报错（`runtimecrawl: root visit <host> failed`），非根页失败有界继续并 Debug。
5. 每页访问、每次等待都有上限；ctx/q.Timeout 终止一切等待；回退空闲窗口（≥3s）必须大于点击→CDP 事件延迟，避免早退冲刷半条请求链。
6. 非 http(s) scheme 永不 emit（不把 `file://`/`dns://` 伪造成 HTTP 资产）；URL 里的 userinfo 永远剥除。
7. IP 根仅精确匹配本 IP 字面量（`sub.127.0.0.1` 这种伪后缀没有子域关系）。

## 依赖

- 出：`internal/capability`、`internal/netx`（仅 `Validate`）；外部 `github.com/go-rod/rod`（launcher/proto；go.mod 中由间接提升为直接依赖，版本 v0.116.2 不变）、`golang.org/x/net/publicsuffix`。
- 入：`cmd/xlens`（构造适配器并注册 `runtime_crawl` executor）。
- 红线：不 import `internal/api`/`internal/mcp`/`internal/service`；PD 类型不出本包（本包也不再用 PD 爬虫引擎）。当前无违例。

## 失败模式与日志

- Chrome 缺失/启动失败：`runtimecrawl: start local Chrome (install chromium/google-chrome or set adapters.runtimecrawl.chrome_path): <err>`，绝不静默伪成功。
- 坏根/坏 OutOfScope 正则/坏代理：启动浏览器**之前**即时报错。
- 单页失败：Debug `page visit failed, continuing`（含 in-scope url 与错误；错误串不含正文）。
- 点击失败：Debug `click failed`（reason + err，**不含元素文本**）。
- 结束摘要 Debug `runtimecrawl finished`：pages/results/similar_merged/similar_over_limit/interactions/blocked_scheme/blocked_out_of_scope/cross_origin_scripts/popups_closed/dialogs_accepted——全部无内容计数。
- 日志永不包含：URL 之外的正文/头/Cookie/存储值；被拦截 URL 也不落日志（防 query 串泄漏）。

## 测试

`go test -race ./internal/adapter/runtimecrawl`。纯单测见上表。真浏览器集成（`browser_test.go`）：

- `TestBrowserCrawlSPAIntegration`：httptest SPA + 127.0.0.2 CDN（真跨域）——懒加载 tab 触发的运行时 fetch、重复 query 值合并为一个代表 URL、hash 路由记录、/docs 二跳真导航、表单结构进 document 记录且 POST 从未发生、logout 形态的 tab 与链接从未点击/从未导航（服务端计数断言）、跨域脚本不放行 emit（诊断计数）、正文/Set-Cookie canary 六连既不进结果也不进日志（采集 slog 缓冲断言）。
- `TestBrowserCrawlBudgets`：`MaxResults` 截停为正常返回（数量恰等），`MaxPages=1` 不再导航第二页（hit 计数为零、无 docs document 记录）。
- `TestBrowserCrawlQueryTimeoutIsBoundedAndChromeReleased`：挂死根 → 显式错误且总时长受 q.Timeout 约束。
- `TestBrowserCrawlEmitErrorPropagates`：首个 emit 错误即停并原样向上。
- Chrome 解析顺序：`XL_RUNTIME_CRAWL_CHROME_PATH` → `launcher.LookPath()` → playwright 缓存（本仓库 CI 镜像常见）。全无 → `t.Skip` 明确提示；**测试不安装浏览器、不依赖公网**。

## 已知限制与技术债（主 agent 接入前须知）

1. **新弹窗的一次性加载不受 Fetch 门约束**：Fetch 门是 per-session 的，window.open 创建的新 target 在被关闭前可能完成一次未门控请求（其 URL 会作为 `popup` 观察记录、随后关闭）。需要全 target 门控时再引入 auto-attach。
2. Service Worker 发出的请求不经过本 tab session（不可见）；同理 iframe 内文档只经网络层观察其请求、不做 DOM 抽取与点击。
3. `MaxPages`/`MaxResults` 按合同使用；`KnownFiles`、`ScrapeJSResponses`、`JSLuice`、`MaxBodyBytes` 对运行时引擎无意义，明确忽略（无robots/sitemap 扫描——那是 katana standard 的强项）。
4. 危险词表子串匹配有意保守（会把 "delete request" 之类的联系表单页也拦在导航之外），方向是安全侧；精化为 token/语义级匹配是后续增量。
5. popup/route 候选的 fragment 保留规则与资产 URL 的 fragment 剥除规则并存：reducer 若按 value 严格匹配可能出现 `…/#/about` 与 `…/` 两条记录并存（前者是路由，后者是文档），接入时请按需归并。
6. 单 tab 串行访问：吞吐不是 v1 目标（确定性优先）；浏览器实例池化、并发 tab 是后续增量。
7. 主链使用独立 `runtime_crawl` capability 与 `exec.RuntimeCrawl`，reducer 复用 `reduce.Crawl`；Observation 不与标准 `crawl` 混淆。阶段 record 仍是 `CrawlRecord{URL,Method,StatusCode,Forms}`，Tag 只在 `capability.CrawlResult` 内保留，不进入下游 record。

## 延伸阅读

- [internal/adapter/katana](../katana/README.md)：standard 引擎与“已知文件/JS 抓取”互补面。
- [internal/adapter/httpx](../httpx/README.md)：本地 Chrome/代理语义的既有先例（screenshot/headless）。
- [internal/scanner/exec](../../scanner/exec/README.md)：能力注入与代理/限速裁决层。
- `穿透资料 rad 逆向分析/02-源码逻辑重建.md`：CDP Fetch 门、交互与去重的对照实现（rad 的 MITM/stealth/录制回放被本包明确不做）。
