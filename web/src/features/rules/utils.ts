export const RULES_TABS = ['templates', 'fingerprints', 'dicts'] as const
export type RulesTab = (typeof RULES_TABS)[number]

export const SEVERITY_ORDER = [
  'critical',
  'high',
  'medium',
  'low',
  'info',
] as const

export const SEVERITY_LABELS: Record<string, string> = {
  critical: '严重',
  high: '高危',
  medium: '中危',
  low: '低危',
  info: '信息',
  unknown: '未知',
}

export const TEMPLATE_SCOPE_OPTIONS = [
  { value: '', label: '全部来源' },
  { value: 'community', label: '官方模板' },
  { value: 'custom', label: '自建/移植' },
]

export const TEMPLATE_STATUS_OPTIONS = [
  { value: '', label: '全部状态' },
  { value: '1', label: '已启用' },
  { value: '0', label: '已禁用' },
]

export const FINGERPRINT_FIELDS: Array<{
  value: Api.Rules.Fingerprint['field']
  label: string
}> = [
  { value: 'body', label: '响应体 body' },
  { value: 'title', label: '标题 title' },
  { value: 'server', label: 'Server 头' },
  { value: 'headers', label: '响应头 headers' },
  { value: 'url', label: 'URL' },
  { value: 'cert', label: '证书 cert' },
  { value: 'favicon', label: 'Favicon' },
]

export function fingerprintFieldLabel(field: string): string {
  return FINGERPRINT_FIELDS.find((item) => item.value === field)?.label ?? field
}

export const SYNC_SOURCE_OPTIONS = [
  { value: '', label: '自动选择源（推荐）' },
  {
    value:
      'https://ghfast.top/https://github.com/projectdiscovery/nuclei-templates/archive/refs/heads/main.zip',
    label: 'ghfast.top 镜像',
  },
  {
    value:
      'https://gh-proxy.com/https://github.com/projectdiscovery/nuclei-templates/archive/refs/heads/main.zip',
    label: 'gh-proxy.com 镜像',
  },
  {
    value:
      'https://gitee.com/HAYPO/nuclei-templates/repository/archive/master.zip',
    label: 'Gitee HAYPO 镜像',
  },
  {
    value:
      'https://github.com/projectdiscovery/nuclei-templates/archive/refs/heads/main.zip',
    label: 'GitHub 官方',
  },
  { value: '__custom__', label: '自定义源…' },
]

export const NEW_TEMPLATE_YAML = `id: xlens-custom-template
info:
  name: XLens Custom Template
  author: xlens
  severity: info
  description: Custom HTTP detection
  tags: custom
http:
  - method: GET
    path:
      - "{{BaseURL}}/"
    matchers:
      - type: status
        status:
          - 200
`

export const DICT_NAMES: Array<{
  value: Api.Rules.Dictionary['name']
  label: string
}> = [
  { value: 'subdomain-brute', label: '子域名爆破字典' },
  { value: 'file-fuzz', label: '目录/文件 fuzz 字典' },
]

/** 触发浏览器下载 Blob 并释放 object URL */
export function saveBlob(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob)
  const anchor = document.createElement('a')
  anchor.href = url
  anchor.download = filename
  anchor.click()
  URL.revokeObjectURL(url)
}

/** 模板文件名：去掉 xray- 前缀，保留 yaml 后缀 */
export function templateFilename(path: string, fallbackId: string): string {
  const base = path.split(/[\\/]/).pop() || `${fallbackId}.yaml`
  return base.replace(/^xray-/, '')
}

/** 解析逗号/空格分隔的 tags */
export function parseTags(value: string): string[] {
  return [
    ...new Set(
      value
        .split(/[,，\s]+/)
        .map((item) => item.trim())
        .filter(Boolean)
    ),
  ]
}
