import {
  GitFork,
  Globe,
  Network,
  Radar,
  ShieldAlert,
  ShieldCheck,
  type LucideIcon,
} from 'lucide-react'

/** 扫描策略的图标与类别色（全站唯一一份） */
export type StrategyVisual = {
  icon: LucideIcon
  className: string
}

const STRATEGY_VISUALS: Record<string, StrategyVisual> = {
  subdomain: { icon: GitFork, className: 'text-info' },
  web: { icon: Globe, className: 'text-primary' },
  network: { icon: Network, className: 'text-success' },
  full: { icon: Radar, className: 'text-warning' },
  tls: { icon: ShieldCheck, className: 'text-info' },
  vuln: { icon: ShieldAlert, className: 'text-destructive' },
}

/** 未知策略回落到雷达图标 + 中性色，不抛错 */
export function strategyVisual(name?: string | null): StrategyVisual {
  return (
    (name ? STRATEGY_VISUALS[name] : undefined) ?? {
      icon: Radar,
      className: 'text-muted-foreground',
    }
  )
}

/** 需要轮询的活跃状态（终态不再刷新） */
const ACTIVE_STATUSES = new Set<string>([
  'pending',
  'running',
  'pausing',
  'cancelling',
])

export function isScanActive(status?: string | null): boolean {
  return !!status && ACTIVE_STATUSES.has(status)
}

/** 状态 Tab 的 URL 枚举值（zod 需要非空元组） */
export const SCAN_STATUS_VALUES = [
  '',
  'running',
  'pending',
  'completed',
  'failed',
] as const

export type ScanStatusTab = (typeof SCAN_STATUS_VALUES)[number]

/** 列表 URL 允许的完整状态过滤（比 Tab 多，支持仪表盘下钻） */
export const SCAN_STATUS_FILTER_VALUES = [
  '',
  'pending',
  'running',
  'pausing',
  'paused',
  'cancelling',
  'completed',
  'failed',
  'cancelled',
] as const

/** 状态 Tab 的固定顺序与文案 */
export const SCAN_STATUS_TABS: ReadonlyArray<{
  value: ScanStatusTab
  label: string
}> = [
  { value: '', label: '全部' },
  { value: 'running', label: '运行中' },
  { value: 'pending', label: '等待中' },
  { value: 'completed', label: '已完成' },
  { value: 'failed', label: '失败' },
]

/** 完整状态文案（详情页描述等纯文本场景） */
export const SCAN_STATUS_LABELS: Record<string, string> = {
  pending: '等待中',
  running: '运行中',
  pausing: '暂停中',
  paused: '已暂停',
  cancelling: '取消中',
  completed: '已完成',
  failed: '失败',
  cancelled: '已取消',
}

/** 列表页 URL search 的形状（与路由 zod schema 保持一致） */
export type ScansSearch = {
  project_id: string
  status: ScanStatusTab
  q: string
  strategy: string
  batch_id: string
  page: number
  pageSize: number
}

/** 目标输入解析：按换行/逗号拆分、去空白、保序去重（大小写不敏感） */
export function parseTargets(text: string): string[] {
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

/** 页头/表格的目标摘要：前 N 个，超出用 +N 表示 */
export function targetSummary(
  targets: string[] | undefined | null,
  max = 2
): string {
  const list = targets ?? []
  if (!list.length) return '—'
  const shown = list.slice(0, max).join('、')
  return list.length > max ? `${shown} +${list.length - max}` : shown
}

/** 任务展示名：优先用户命名，否则回落到策略标题，再回落到 `扫描任务 #seq` */
export function scanDisplayName(
  scan: Pick<Api.Scan.Scan, 'name' | 'pipeline' | 'seq'>,
  strategyTitles?: Record<string, string>
): string {
  if (scan.name?.trim()) return scan.name.trim()
  const title = strategyTitles?.[scan.pipeline] ?? scan.pipeline
  return title ? `${title} #${scan.seq}` : `扫描任务 #${scan.seq}`
}

/** 去掉 `scan_` 前缀后的短 ID */
export function shortScanId(id?: string | null): string {
  if (!id) return '—'
  return id.replace(/^scan_/, '').slice(0, 8)
}

/** 目标数量 → 执行方式文案 */
export function executionLabel(count: number): string {
  return count > 1 ? `按目标拆分为 ${count} 个任务` : '合并为一个任务'
}

/** 生命周期动作 */
export type ScanLifecycleAction = 'pause' | 'resume' | 'cancel' | 'retry'

export const LIFECYCLE_LABELS: Record<ScanLifecycleAction, string> = {
  pause: '暂停',
  resume: '恢复',
  cancel: '停止',
  retry: '重试',
}

/** 批量动作（生命周期 + 删除） */
export type ScanBatchAction = Api.Scan.BatchScanAction

export const BATCH_ACTION_LABELS: Record<ScanBatchAction, string> = {
  pause: '暂停',
  resume: '恢复',
  cancel: '停止',
  retry: '重试',
  delete: '删除',
}

/** 状态可用操作：与后端状态机一致，避免展示必然失败的动作 */
export function lifecycleActionsFor(status: string): ScanLifecycleAction[] {
  const actions: ScanLifecycleAction[] = []
  if (status === 'running' || status === 'pending') actions.push('pause')
  if (status === 'paused') actions.push('resume')
  if (status === 'failed') actions.push('retry')
  if (['running', 'paused', 'pending'].includes(status)) actions.push('cancel')
  return actions
}

/** 只有终态任务可以重新扫描 / 删除 */
export function isTerminalStatus(status: string): boolean {
  return ['completed', 'failed', 'cancelled'].includes(status)
}
