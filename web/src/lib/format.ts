import { format, formatDistanceToNowStrict } from 'date-fns'
import { zhCN } from 'date-fns/locale'

/**
 * 全站统一的时间 / 耗时 / 数量格式化。
 *
 * 业务页面不要各写一份：扫描列表、详情、仪表盘、计划与资产中心都复用
 * 这里的实现，保证空值、时区与中文文案一致。
 */

/** RFC3339 → 本地时间 `yyyy-MM-dd HH:mm`；空值或非法时间返回 `—` */
export function formatDateTime(value?: string | null): string {
  if (!value) return '—'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return '—'
  return format(date, 'yyyy-MM-dd HH:mm')
}

/** RFC3339 → 相对时间（例如「3 天前」）；一分钟内显示「刚刚」 */
export function formatFromNow(value?: string | null): string {
  if (!value) return '—'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return '—'
  if (Math.abs(Date.now() - date.getTime()) < 60_000) return '刚刚'
  return formatDistanceToNowStrict(date, { locale: zhCN, addSuffix: true })
}

/**
 * 起止时间 → 可读耗时 `1h 2m 3s` / `2m 3s` / `3s`。
 * 未开始或时间倒挂返回 `—`；未结束时按当前时间计算。
 */
export function formatDuration(
  startIso?: string | null,
  endIso?: string | null
): string {
  if (!startIso) return '—'
  const start = new Date(startIso).getTime()
  if (Number.isNaN(start)) return '—'
  const end = endIso ? new Date(endIso).getTime() : Date.now()
  if (Number.isNaN(end)) return '—'
  const ms = end - start
  if (ms < 0) return '—'

  const totalSeconds = Math.floor(ms / 1000)
  const hours = Math.floor(totalSeconds / 3600)
  const minutes = Math.floor((totalSeconds % 3600) / 60)
  const seconds = totalSeconds % 60
  if (hours > 0) return `${hours}h ${minutes}m ${seconds}s`
  if (minutes > 0) return `${minutes}m ${seconds}s`
  return `${seconds}s`
}

/** Go `time.Duration`（纳秒整数）→ 中文可读时长，例如「约 2 分钟」 */
export function formatNsDuration(ns?: number | null): string {
  if (!ns || ns <= 0) return '—'
  const totalSeconds = Math.round(ns / 1e9)
  if (totalSeconds < 60) return `${totalSeconds} 秒`
  const minutes = Math.round(totalSeconds / 60)
  if (minutes < 60) return `约 ${minutes} 分钟`
  const hours = Math.round(minutes / 60)
  return `约 ${hours} 小时`
}

/** 大数字 → `1.2K` / `3.4M` / `5.6B`；空值返回 `—` */
export function formatCount(n?: number | null): string {
  if (n === null || n === undefined) return '—'
  if (n >= 1e9) return `${(n / 1e9).toFixed(2)}B`
  if (n >= 1e6) return `${(n / 1e6).toFixed(2)}M`
  if (n >= 1e3) return `${(n / 1e3).toFixed(1)}K`
  return String(n)
}

/** 完成数 / 总数 → 0–100 的整数百分比；总数为 0 时返回 0 */
export function progressPercent(
  done?: number | null,
  total?: number | null
): number {
  if (!total || total <= 0) return 0
  const percent = Math.round(((done ?? 0) / total) * 100)
  return Math.min(100, Math.max(0, percent))
}
