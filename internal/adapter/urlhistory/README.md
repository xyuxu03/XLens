# internal/adapter/urlhistory — 公共归档历史 URL 采集

纯 Go、无 CGO 的历史 URL 采集核心（Wayback CDX / AlienVault OTX 默认源，
Common Crawl 保持显式配置），通过统一 `Source` 接口聚合，供
`url_history` capability 与固定 Recipe 的 `archive` stage 使用。

## 对外契约（Use this package）

- `Fetcher.Fetch(ctx, Query)`：聚合所有 source，输出过滤/去重后的
  `Record{Original, Normalized, Host, Source, Timestamp, Status, MimeType}`。
- 游标为**页级可重放**语义：budget 中途停止返回"重放当前请求"的游标
  （空串 = 从头重放），续跑会重交付同页记录，调用方按 `Normalized` 去重。
- HTTP 一律走注入的 `*http.Client`（exec 层为 public-only egress 客户端），
  本包从不自行拨号。

## 失败语义（重要）

| 情形 | 行为 |
|---|---|
| 单个 source 失败 | 记入 `Result.Errors`，其余 source 不受影响；有部分成功时**不算失败** |
| **全部** source 失败 | capability shim `QueryFetcher.Fetch` 返回**显式聚合错误**（绝不静默空结果） |
| Recipe 侧 | `archive` stage 为 `optional + on_failure: continue`：全源失败只让该 stage 报告失败，**后续 http 仍照常执行** |

核心（`Fetcher`）始终把逐源错误放进 `Result.Errors`；"全部失败 ⇒ 错误"
的升级发生在 capability shim，保持核心可独立单测。

## 预算

`LimitPerSource`（默认 1000）、`TotalLimit`、`MaxPages`、`MaxBodyBytes`
（默认 8 MiB）、`PageDelay` 全部在 adapter/executor 默认值内；公共源不是
per-scan 可调旋钮。
