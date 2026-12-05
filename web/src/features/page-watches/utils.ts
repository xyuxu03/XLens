/** 监控相关展示常量与纯函数。 */

export const WATCH_KIND_LABELS: Record<Api.PageWatch.WatchKind, string> = {
  page: '页面',
  js: 'JS 资产',
}

export const CHANGE_KIND_META: Record<
  Api.PageWatch.ChangeKind,
  { label: string; tone: 'neutral' | 'info' | 'warning' | 'destructive' }
> = {
  unchanged: { label: '无变化', tone: 'neutral' },
  status: { label: '状态变化', tone: 'info' },
  body: { label: '正文变化', tone: 'warning' },
  both: { label: '正文+状态', tone: 'destructive' },
}

/** 0–100 相似度 → 百分数文案 */
export function similarityPercent(similarity?: number | null): string {
  if (similarity === null || similarity === undefined) return '—'
  const percent = Math.max(0, Math.min(100, similarity * 100))
  return `${percent.toFixed(1)}%`
}

/**
 * 间隔秒数 → 中文可读时长（纯秒单位；interval_seconds 在响应与请求
 * 中一致，无需任何 Duration 纳秒换算）。
 */
export function intervalLabel(seconds: number | undefined | null): string {
  if (!seconds || seconds <= 0) return '—'
  if (seconds < 60) return `${seconds} 秒`
  if (seconds % 3600 === 0) return `约 ${Math.round(seconds / 3600)} 小时`
  if (seconds % 60 === 0) return `约 ${Math.round(seconds / 60)} 分钟`
  return `${seconds} 秒`
}

/** cron 优先展示；间隔展示用秒单位的 intervalLabel。 */
export function watchIntervalLabel(watch: Api.PageWatch.Watch): string {
  if (watch.cron) return `cron ${watch.cron}`
  return intervalLabel(watch.interval_seconds)
}

export type WatchFormValues = {
  url: string
  kind: Api.PageWatch.WatchKind
  enabled: boolean
  intervalSeconds: string
  cron: string
}

export type WatchFormIssues = Partial<
  Record<'url' | 'schedule' | 'intervalSeconds', string>
>

/** 60 秒 – 30 天（后端 MinInterval/MaxInterval）。 */
export const WATCH_INTERVAL_BOUNDS = {
  min: 60,
  max: 30 * 24 * 3600,
} as const

export function validateWatchForm(values: WatchFormValues): WatchFormIssues {
  const issues: WatchFormIssues = {}
  if (!values.url.trim()) {
    issues.url = '请填写要监控的 http(s) URL'
  } else {
    try {
      const parsed = new URL(values.url.trim())
      if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') {
        issues.url = '仅支持 http / https'
      } else if (parsed.username || parsed.password) {
        issues.url = 'URL 不能包含凭据'
      }
    } catch {
      issues.url = 'URL 格式无效'
    }
  }
  const interval = values.intervalSeconds.trim()
  if (values.cron.trim()) {
    const fields = values.cron.trim().split(/\s+/)
    if (fields.length !== 5 && fields.length !== 6) {
      issues.schedule = 'cron 需要 5 或 6 段'
    }
    if (interval) {
      issues.schedule = '间隔与 cron 二选一'
    }
  } else if (!interval) {
    issues.schedule = '填写抓取间隔或 cron'
  } else {
    const seconds = Number(interval)
    if (!Number.isFinite(seconds) || !Number.isInteger(seconds)) {
      issues.intervalSeconds = '间隔必须是整数秒'
    } else if (seconds < WATCH_INTERVAL_BOUNDS.min) {
      issues.intervalSeconds = `最短 ${WATCH_INTERVAL_BOUNDS.min} 秒`
    } else if (seconds > WATCH_INTERVAL_BOUNDS.max) {
      issues.intervalSeconds = `最长 ${WATCH_INTERVAL_BOUNDS.max} 秒（约 30 天）`
    }
  }
  return issues
}

export function watchToFormValues(watch: Api.PageWatch.Watch): WatchFormValues {
  return {
    url: watch.url,
    kind: watch.kind,
    enabled: watch.enabled,
    // interval_seconds 在 API 上就是整数秒（cron 模式为 0）
    intervalSeconds:
      watch.interval_seconds > 0 ? String(watch.interval_seconds) : '',
    cron: watch.cron ?? '',
  }
}
