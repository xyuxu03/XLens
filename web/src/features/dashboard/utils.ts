export type TrendDays = 7 | 30

export const TREND_OPTIONS: Array<{ value: TrendDays; label: string }> = [
  { value: 7, label: '近 7 天' },
  { value: 30, label: '近 30 天' },
]

/** 资产类型 → 资产中心维度 key */
export function assetTabForType(type: string): string {
  return type === 'domain' ? 'subdomain' : type
}

export const ASSET_TYPE_LABELS: Record<string, string> = {
  domain: '域名',
  subdomain: '子域名',
  ip: 'IP',
  cidr: 'C 段',
  port: '端口',
  service: '服务',
  url: 'URL',
  webapp: '站点',
  endpoint: '端点',
  vulnerability: '漏洞',
  technology: '指纹',
  certificate: '证书',
  asn: 'ASN',
  cdn: 'CDN',
  waf: 'WAF',
  secret: '敏感信息',
  other: '其他',
}

export function assetTypeLabel(type: string): string {
  return ASSET_TYPE_LABELS[type] ?? type
}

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
}

export const SEVERITY_COLORS: Record<string, string> = {
  critical: 'var(--severity-critical)',
  high: 'var(--severity-high)',
  medium: 'var(--severity-medium)',
  low: 'var(--severity-low)',
  info: 'var(--severity-info)',
}

export const STATUS_ORDER: Api.Scan.ScanStatus[] = [
  'pending',
  'running',
  'pausing',
  'paused',
  'cancelling',
  'completed',
  'failed',
  'cancelled',
]

/** 求和，忽略 undefined */
export function sumValues(record?: Record<string, number> | null): number {
  if (!record) return 0
  return Object.values(record).reduce((sum, value) => sum + value, 0)
}

const BYTES_MB = 1024 ** 2
const BYTES_GB = 1024 ** 3
const BYTES_TB = 1024 ** 4

/** 字节 → 可读大小（JS 位运算只有 32 位，必须用幂运算） */
export function formatBytes(value?: number | null): string {
  if (value === null || value === undefined) return '—'
  if (value >= BYTES_TB) return `${(value / BYTES_TB).toFixed(1)} TB`
  if (value >= BYTES_GB) return `${(value / BYTES_GB).toFixed(1)} GB`
  return `${(value / BYTES_MB).toFixed(1)} MB`
}

/** 秒 → 可读运行时长 */
export function formatUptime(seconds?: number | null): string {
  if (!seconds || seconds < 0) return '—'
  const days = Math.floor(seconds / 86400)
  const hours = Math.floor((seconds % 86400) / 3600)
  const minutes = Math.floor((seconds % 3600) / 60)
  if (days > 0) return `${days} 天 ${hours} 小时`
  if (hours > 0) return `${hours} 小时 ${minutes} 分`
  return `${minutes} 分`
}

/** 图表 X 轴短日期 `MM-DD` */
export function shortDay(date: string): string {
  return date.slice(5)
}
