export const SCHEDULE_TABS = ['planning', 'monitor'] as const
export type ScheduleTab = (typeof SCHEDULE_TABS)[number]

/** 计划页 URL search（与路由 zod schema 保持一致） */
export type SchedulesSearch = {
  tab: ScheduleTab
  project_id: string
  q: string
  kind: string
  status: string
  page: number
  pageSize: number
}

export const KIND_LABELS: Record<string, string> = {
  cron: '周期任务',
  once: '单次任务',
  monitor: '资产持续监控',
}

export type ChangeTone =
  | 'success'
  | 'info'
  | 'warning'
  | 'destructive'
  | 'neutral'

export const CHANGE_TYPE_META: Record<
  string,
  { label: string; tone: ChangeTone }
> = {
  new: { label: '新增', tone: 'success' },
  update: { label: '变更', tone: 'info' },
  removed: { label: '消失', tone: 'destructive' },
  reappeared: { label: '恢复', tone: 'warning' },
}

export function changeTypeMeta(type: string) {
  return CHANGE_TYPE_META[type] ?? { label: type, tone: 'neutral' as const }
}

/** 执行规则：单次任务展示运行时间，其余展示 cron */
export function scheduleRuleLabel(schedule: Api.Schedule.Schedule): string {
  if (schedule.kind === 'once') return schedule.run_at || '—'
  return schedule.cron || '—'
}

/** 目标输入：按换行/逗号拆分、去空白、保序去重 */
export function parseTargetsText(text: string): string[] {
  const seen = new Set<string>()
  const targets: string[] = []
  for (const raw of text.split(/[\n,]+/)) {
    const value = raw.trim()
    if (!value) continue
    const key = value.toLowerCase()
    if (seen.has(key)) continue
    seen.add(key)
    targets.push(value)
  }
  return targets
}

/** ISO → `datetime-local` 输入值（本地时区） */
export function toDateTimeLocal(iso?: string | null): string {
  if (!iso) return ''
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return ''
  const pad = (value: number) => String(value).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(
    date.getDate()
  )}T${pad(date.getHours())}:${pad(date.getMinutes())}`
}

/** `datetime-local` 输入值 → ISO；空值返回 undefined */
export function fromDateTimeLocal(value: string): string | undefined {
  if (!value) return undefined
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return undefined
  return date.toISOString()
}

export const MONITOR_SINCE_OPTIONS = [
  { value: '24h', label: '近 24 小时' },
  { value: '7d', label: '近 7 天' },
  { value: '30d', label: '近 30 天' },
]
