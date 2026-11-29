/** 通知事件中文标签；未知事件原样展示。 */
export const EVENT_LABELS: Record<string, string> = {
  scan_completed: '扫描完成',
  scan_failed: '扫描失败',
  new_assets: '新增资产',
  vuln_found: '发现漏洞',
  intel_new: '情报监控新结果',
}

/** 渠道类型中文标签；未知类型原样展示。 */
export const KIND_LABELS: Record<string, string> = {
  webhook: 'Webhook',
  feishu: '飞书',
  dingtalk: '钉钉',
  wecom: '企业微信',
  wps: 'WPS 协作',
  serverchan: 'Server酱',
  telegram: 'Telegram',
}

/** 渠道类型的一句话说明，展示在新建/编辑弹窗中。 */
export const KIND_DESCRIPTIONS: Record<string, string> = {
  webhook: '通用 HTTP POST 回调，适合自建接收端。',
  feishu: '飞书群自定义机器人，支持签名密钥。',
  dingtalk: '钉钉群自定义机器人，支持加签密钥。',
  wecom: '企业微信群机器人 Webhook。',
  wps: 'WPS 协作 Webhook，需要授权 Key 校验。',
  serverchan: '通过 Server酱 推送到微信。',
  telegram: 'Telegram Bot 推送到指定会话。',
}

export type ConfigField = {
  key: string
  label: string
  placeholder?: string
  /** 敏感字段使用 password 输入框 */
  secret?: boolean
  required?: boolean
  help?: string
}

/** 各渠道类型对应的配置字段（顺序即渲染顺序）。 */
export const KIND_CONFIG_FIELDS: Record<string, ConfigField[]> = {
  webhook: [
    {
      key: 'url',
      label: 'Webhook URL',
      placeholder: 'https://example.com/webhook',
      required: true,
    },
    {
      key: 'secret',
      label: '签名密钥（可选）',
      placeholder: '用于 X-Signature 校验',
      secret: true,
      help: '填写后请求会附带 HMAC 签名头。',
    },
  ],
  feishu: [
    {
      key: 'webhook_url',
      label: '飞书 Webhook 地址',
      placeholder: 'https://open.feishu.cn/open-apis/bot/v2/hook/...',
      required: true,
    },
    {
      key: 'secret',
      label: '签名密钥（可选）',
      placeholder: '机器人安全设置中的签名校验密钥',
      secret: true,
    },
  ],
  dingtalk: [
    {
      key: 'webhook_url',
      label: '钉钉 Webhook 地址',
      placeholder: 'https://oapi.dingtalk.com/robot/send?access_token=...',
      required: true,
    },
    {
      key: 'secret',
      label: '加签密钥（可选）',
      placeholder: '机器人安全设置中的加签密钥',
      secret: true,
    },
  ],
  wecom: [
    {
      key: 'webhook_url',
      label: '企业微信 Webhook 地址',
      placeholder: 'https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=...',
      required: true,
    },
  ],
  wps: [
    {
      key: 'url',
      label: 'WPS 回调地址',
      placeholder: 'https://example.com/wps/callback',
      required: true,
    },
    {
      key: 'secret',
      label: '签名密钥（可选）',
      placeholder: '用于回调签名校验',
      secret: true,
    },
    {
      key: 'key',
      label: '授权 Key',
      placeholder: 'WPS 协作授权 Key',
      secret: true,
      required: true,
    },
  ],
  serverchan: [
    {
      key: 'key',
      label: 'SendKey',
      placeholder: 'SCT...',
      secret: true,
      required: true,
      help: '在 Server酱 控制台获取的 SendKey。',
    },
  ],
  telegram: [
    {
      key: 'bot_token',
      label: 'Bot Token',
      placeholder: '123456789:AA...',
      secret: true,
      required: true,
    },
    {
      key: 'chat_id',
      label: 'Chat ID',
      placeholder: '-1001234567890',
      required: true,
      help: '可填写用户、群组或频道的会话 ID。',
    },
  ],
}

/** 后端返回的 config 值统一转成字符串，避免输入框拿到非字符串值。 */
export function toConfigStrings(
  config: Record<string, unknown>
): Record<string, string> {
  const result: Record<string, string> = {}
  for (const [key, value] of Object.entries(config)) {
    if (value === null || value === undefined) continue
    result[key] = typeof value === 'string' ? value : String(value)
  }
  return result
}

/** WPS 渠道的回调地址（由控制台域名拼出）。 */
export function wpsCallbackUrl(id: string): string {
  const origin = typeof window === 'undefined' ? '' : window.location.origin
  return `${origin}/api/v1/webhooks/wps/${id}`
}
