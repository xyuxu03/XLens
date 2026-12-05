# internal/notify — 外部通知渠道投递

> 分层与依赖红线见 [docs/module-map.md](../../docs/module-map.md)；仓库总览见 [README.md](../../README.md)。
> 本包只负责“渲染 + HTTP 投递”，不负责事件订阅、去重、重试或渠道持久化；这些在 `internal/service` 的通知 worker 中完成。

## Summary

`internal/notify` 把一条已渲染的通知投递到七种外部渠道：通用签名 Webhook、飞书、钉钉、企业微信、Server酱、Telegram 与 WPS。对外入口是 `Send`（按 kind 分派）、`ValidateConfig`（创建/更新渠道时校验配置键）与 `Message`（统一消息模型及 `Text`/`Markdown` 渲染）。渠道配置一律是 `map[string]any`，值必须是字符串；每种 kind 的必填/可选键由 `configSpecs` 单点定义，避免校验与发送逻辑漂移。

本包**不负责**决定何时发送、订阅哪些事件、失败重试或记录投递游标；`NotificationService` 从全局事件流读取事件后调用 `notify.Send`。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| notify.go | 渠道常量、`configSpecs`/`ValidateConfig`、`Message` 渲染、`Send` 与六个 sender。 |
| notify_test.go | 签名 Webhook、非 2xx 错误、飞书/钉钉报文形状与配置校验。 |

## 对外契约（Use this package）

- `Kinds() []string`：返回全部支持的 kind：`webhook`、`feishu`、`dingtalk`、`wecom`、`serverchan`、`telegram`、`wps`，顺序固定。
- `ValidateConfig(kind string, cfg map[string]any) error`：未知 kind、缺失必填键、必填值为空字符串、非字符串值、未知键都会返回错误。各 kind 契约：
  - `webhook`：必填 `url`，可选 `secret`；
  - `feishu`：必填 `webhook_url`，可选 `secret`；
  - `dingtalk`：必填 `webhook_url`，可选 `secret`；
  - `wecom`：必填 `webhook_url`；
  - `serverchan`：必填 `key`；
  - `telegram`：必填 `bot_token`、`chat_id`；
  - `wps`：必填 `url`，可选 `secret`、`key`（WPS 协作 webhook 机器人，markdown 载荷 + 签名头）；配置 `key` 后控制台展示入站回调地址，群 @机器人 可触发扫描任务。
- `Send(ctx, hc *http.Client, kind string, cfg map[string]any, msg Message) error`：`hc == nil` 时使用 `http.DefaultClient`；未知 kind 返回错误；HTTP 状态非 2xx 时读取最多 512 字节响应体并返回 `channel returned <code>: <body>`。请求绑定 `ctx`，取消会中止投递；本函数不重试、不超时（由传入 client/ctx 控制）。
- `Message{Event, Title, Lines, URL}`：`Text()` 输出 `Title` + 逐行 `Lines` + 可选 `URL`；`Markdown()` 输出加粗标题、`- ` 列表项与 `[查看详情](URL)`。
- `sendWebhook`：把 `Message` 序列化为 JSON POST 到 `url`；始终带 `X-XLens-Event: <event>`；配置 `secret` 时附加 `X-XLens-Signature: sha256=<hex(HMAC-SHA256(secret, body))>`，接收方应对原始 body 重新计算。
- `sendFeishu`：发送 `{"msg_type":"text","content":{"text": Text()}}`；带 `secret` 时以 `timestamp+"\n"+secret` 为 HMAC key、空消息计算签名，附加 `timestamp` 与 `sign`（base64）。
- `sendDingTalk`：发送 markdown 报文；带 `secret` 时 `sign = url.QueryEscape(base64(HMAC-SHA256(secret, timestamp+"\n"+secret)))`，以毫秒时间戳拼到 webhook URL 查询串。
- `sendWeCom`：发送 `msgtype=markdown` 与 `markdown.content`。
- `sendServerChan`：POST `https://sctapi.ftqq.com/<key>.send`，表单字段 `title`/`desp`。
- `sendTelegram`：POST `https://api.telegram.org/bot<bot_token>/sendMessage`，JSON 含 `chat_id`、`text`、`disable_web_page_preview=true`。

## 状态与生命周期

本包无状态：没有包级可变数据、goroutine、定时器或文件。`*http.Client` 由调用方持有和复用，本包不关闭连接池。`Message` 是值类型。

## 不变量

1. 新增渠道时必须同时更新 `configSpecs` 与 `Send` 的 switch，否则校验会通过但投递失败，或反之。
2. 所有配置值必须按字符串读取（`str` 会 TrimSpace）；不要在 sender 中引入非字符串类型，否则 `ValidateConfig` 与实际行为不一致。
3. 通用 Webhook 的签名必须对实际发送的 JSON body 计算，不能对重新序列化的结构体计算，否则接收方验签失败。
4. 飞书/钉钉的签名串必须与各家文档一致：飞书以时间戳和 secret 组合为 key，钉钉把 `timestamp+"\n"+secret` 作为消息内容；改动前需对照测试与厂商文档。
5. `Send` 不得吞掉非 2xx 错误；上层依赖该错误记录投递失败。

## 依赖

- 出：仅标准库（`crypto/hmac`、`crypto/sha256`、`net/http`、`encoding/json` 等），无 `internal/...` 依赖。
- 入：`internal/service/notification.go` 使用 `Send`、`ValidateConfig`、`Message`、`Kinds`；`internal/api` 通过 service 暴露渠道元数据。
- 红线：本包不涉及 storage/adapter；可被 service 安全引用。

## 失败模式与日志

本包不写日志。失败以 error 返回：配置缺键、未知 kind、网络错误、非 2xx。注意不少 IM 厂商在 HTTP 200 响应体里返回 `errcode`/`StatusCode` 错误，本包**不解析响应体**，这类“逻辑失败”会被当作成功；排查投递问题需同时检查厂商返回和上层日志（`internal/service` 记录 `notification delivery failed`）。

## 测试

- `notify_test.go`：签名 Webhook 的正文/签名/事件头、非 2xx 报错、飞书与钉钉报文形状、未知 kind 与配置校验边界（错键、空值、非字符串）。
- 未覆盖：企微、Server酱、Telegram 的真实请求形状；建议用 `httptest` 补报文断言。

## 已知限制与技术债

- 不解析各 IM 响应体中的业务错误码，HTTP 200 可能掩盖失败。
- `sendServerChan` 与 `sendTelegram` 的 API 域名硬编码，无法在测试或私有部署中覆盖（测试仅覆盖前四种）。
- 无重试/退避、无速率限制；重试与游标推进由 service 层负责。
- Feishu 使用 text 而非 interactive 卡片，钉钉/企微使用 markdown；富文本能力有限。

## 延伸阅读

- [docs/module-map.md](../../docs/module-map.md)：分层与红线（service 层如何消费本包）。
- [README.md](../../README.md)：仓库总览。
