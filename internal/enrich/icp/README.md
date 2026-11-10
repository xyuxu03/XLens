# internal/enrich/icp — 工信部 ICP 备案查询

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；仓库总览见 [README.md](../../../README.md)。
> 本包只做 ICP 备案查询，不负责资产入库、索引或页面展示；不要把它当成通用 HTTP 客户端复用。

## Summary

`icp` 查询 MIIT 备案系统（`beian.miit.gov.cn` 对应查询 API），把资产域名富化为备案主体信息。
官方接口带一次性 token 与滑块验证码，且有 WAF 限流，因此本包实现了「取 token → 取验证码 → 求滑块偏移 →
提交 → 按域名查询」的完整流程，并在客户端内部串行化、限速、按域名缓存。对外只有 `Client`（`New` + `Query`）
与 `NormalizeKeyword`；结果类型是 `Result` / `Record`。它不参与
planner→scheduler→queue→worker→exec→reduce→merger 主链路，是扫描完成后的可选富化能力。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| icp.go | `Config`/`Record`/`Result`/`Client`、`New`、`Query`、token 与验证码流程、限速、缓存、`ErrBlocked` |
| slider.go | `SolveSlider`：从两张 base64 PNG 中定位滑块缺口偏移，纯图像处理 |
| icp_test.go | 滑块求解、验证码流程、WAF 拦截、非法代理等单测 |
| live_manual_test.go | 手工触发的真实 MIIT 联调测试（默认跳过） |

## 对外契约（Use this package）

**`New(cfg Config) (*Client, error)`**

- `Config.BaseURL` 为空时使用 `defaultBaseURL`；`Proxy` 支持 `http://` / `socks5://`，解析失败返回错误。
- 零值走默认：`Timeout=30s`、`Interval=2700ms`、`CacheTTL=12h`、`MaxAttempts=3`。
- 注意：`CacheTTL` 为零值会被当成“使用默认 12h”，**无法通过 `Config` 显式关闭缓存**（源码中 `if cfg.CacheTTL == 0` 分支直接赋默认值）；只有 `Client.cfg.CacheTTL <= 0` 的内部判断存在，外部不可达。若需要禁缓存需改代码或加显式开关。

**`(*Client).Query(ctx context.Context, keyword string) (*Result, error)`**

- `keyword` 先经 `NormalizeKeyword`：去协议、路径、端口、userinfo、末尾点，转小写；空串返回 `errors.New("icp query is empty")`。
- 命中缓存直接返回副本，并把 `Result.Cached` 置为 `true`；缓存条目是深拷贝（`Records` 切片复制），调用方可安全修改。
- 未命中时在客户端级互斥锁内串行执行（`Client` 可并发调用，但查询串行化），锁内二次检查缓存。
- 每次真正查询前按 `Interval` 间隔限速；验证码失败最多重试 `MaxAttempts` 次，重试间隔 1200ms。
- WAF 拦截返回哨兵错误 `icp.ErrBlocked`，调用方应直接暴露给操作者，不要立即重试（重试会延长封禁）。
- 支持 `ctx` 取消与超时；`http.Client.Timeout` 与 `ResponseHeaderTimeout` 均为 `Config.Timeout`。

**`NormalizeKeyword(raw string) string`**：纯函数，可单独用于把 URL / host / 域名统一成查询串。

**`Record`**：`Domain`、`ServiceName`、`UnitName`、`NatureName`、`MainLicence`、`ServiceLicence`、
`ContentTypeName`、`UpdateRecordTime`、`LimitAccess`、`Raw`（原始返回行）。**`Result`**：
`Query`、`Total`、`Records`、`FetchedAt`、`Cached`。

## 状态与生命周期

- `Client` 持有内存缓存 `map[string]cacheEntry`，上限 `defaultCacheSize`（512）；写满时随机删一个键。
- 持有一次性 token、token 过期时间、cookie（`http.Client.Jar`）与滑块 sign，全部在 `Client` 内复用。
- 查询串行化依赖 `Client.mu`；没有后台 goroutine、定时器或持久化。
- `Client` 由 `cmd/xlens` 在 `enrich.icp.enabled=true` 时创建，注入 `service.Services.ICPLookup`；
  进程退出即释放，无需显式关闭。

## 不变量

1. 查询必须保持串行 + 最小间隔：MIIT 端点有 WAF，并发或高频请求会被封，破坏后表现为 `ErrBlocked`。
2. `ErrBlocked` 必须原样向上传递，不能被包装成普通错误而丢失 `errors.Is` 语义。
3. 缓存读写必须在锁内完成，且返回副本；直接返回 `*Result` 会让调用方污染缓存。
4. 本包不得 import `internal/service`、`internal/api`、`internal/mcp` 或 `internal/scanner/*`，
   保持为可独立测试的富化客户端。

## 依赖

- 出：仅标准库（`net/http`、`net/http/cookiejar`、`image/*`、`crypto/*` 等）。
- 入：`internal/service`（`Services.ICPLookup` 字段）、`internal/api`（`/api/v1/icp` handler）、
  `cmd/xlens`（按配置创建客户端）。
- 红线：无 depguard 专项规则，但按分层不应反向依赖上层。

## 失败模式与日志

- 网络/解析/HTTP 错误以 `error` 返回；WAF 拦截为 `ErrBlocked`；验证码识别失败会重试，最终返回错误。
- 本包不打日志。REST 层负责映射：`ErrBlocked → 429`、超时 → 504、其余 → 502（见 `internal/api/icp.go`）。
- 排查线索：先看 `enrich.icp.*` 配置是否生效、代理是否可达，再确认 MIIT 是否正在拦截。

## 测试

- `icp_test.go`：`TestNormalizeKeyword`、`TestSolveSliderFindsSquareGap`、`TestQueryCaptchaFlow`
  （用 httptest 模拟 token/验证码/查询）、`TestBlockedResponse`、`TestInvalidProxy`。
- `live_manual_test.go`：真实接口联调，默认跳过，需显式启用。
- 缺口：缓存过期/容量淘汰、并发查询串行化、`ctx` 取消路径没有直接单测。

## 已知限制与技术债

- `Config.CacheTTL` 零值不能关闭缓存（见上）。
- 滑块求解基于固定像素启发式，MIIT 改版会失效；验证码识别失败只能靠重试。
- 缓存是进程内内存，重启即失效，多实例之间不共享。
- `Client` 串行化意味着单个查询会阻塞其他域名查询；高并发场景应在外层排队或限制调用量。

## 延伸阅读

- [internal/service/README.md](../../service/README.md)：`ICPLookup` 的注入点
- [internal/api/README.md](../../api/README.md)：`GET /api/v1/icp` 的错误映射
- [internal/config/README.md](../../config/README.md)：`enrich.icp.*` 配置项
- [docs/module-map.md](../../../docs/module-map.md)
