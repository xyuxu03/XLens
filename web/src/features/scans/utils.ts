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
type StrategyVisual = {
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

/**
 * 策略卡片文案：只说明“会做什么、需要什么、有什么影响”，
 * 不展示内部工具名或英文缩写。
 */
const STRATEGY_DESCRIPTIONS: Record<string, string> = {
  subdomain: '只枚举并解析子域名，不扫描端口，也不抓取网页。',
  web: '探测常见 Web 端口上的站点，再抓取页面链接、接口和前端脚本信息。',
  network: '扫描 IP 网段的端口并识别服务类型，同时检查 Web 与加密服务配置。',
  full: '覆盖子域名、DNS、端口、服务识别、网页抓取、接口与证书等完整资产面，可选择更多发现深度。',
  tls: '只做 DNS 解析和证书采集，并用证书中的域名继续扩展资产。',
  vuln: '在已发现的 Web 资产上检测常见漏洞；开启深度检测后会抓取带参数的链接并检查注入类风险。',
}

/** 未知策略使用通用说明，避免把内部实现细节透出到界面 */
export function strategyDescription(name?: string | null): string {
  return (
    (name ? STRATEGY_DESCRIPTIONS[name] : undefined) ??
    '按该策略对目标执行资产发现。'
  )
}

/**
 * 把后端的范围预估原因转成面向用户的中文提示。
 * 后端原因包含内部阈值名；这里只保留用户能采取行动的结论。
 */
export function estimateReasonText(reasons?: string[] | null): string {
  if (!reasons?.length) return ''
  const messages = new Set<string>()
  for (const reason of reasons) {
    const text = reason.toLowerCase()
    if (text.includes('max_targets')) messages.add('目标数超过当前上限')
    else if (text.includes('max_addresses')) messages.add('地址数超过当前上限')
    else if (text.includes('max_prefixes')) messages.add('网段数超过当前上限')
    else if (text.includes('asn')) messages.add('包含需要先解析的网段目标')
    else messages.add('目标范围超过当前限制，建议缩小范围或确认后继续')
  }
  return messages.size ? `${[...messages].join('；')}。` : ''
}

/**
 * 新建扫描页的固定文案。集中在这里便于审查：面向用户说明“会做什么、
 * 需要什么、有什么影响”，不出现内部工具名和 AI/模型表述。
 */
export const SCAN_CREATE_COPY = {
  targetDescription:
    '任务归属项目；目标支持域名、IP 和网段，每行一个或用逗号分隔。',
  targetPlaceholder: '每行一个目标，支持域名、IP 和网段',
  strategyCardDescription:
    '不同策略覆盖不同的资产范围；规则预设决定并发和请求频率。',
  dastLabel: '深度注入检测',
  dastDescription:
    '爬取网站中的参数链接，检测 SQL 注入、跨站脚本、服务端请求伪造等漏洞。需要漏洞模板，扫描时间和请求量会明显增加。',
  vulnUnavailable:
    '当前没有可用的漏洞模板，漏洞发现策略暂不可用，可先在规则库同步模板。',
  presetDescription:
    '只影响请求速度和并发，不改变扫描范围。更隐蔽的档位速度更慢，激进档位更快但更容易触发限流。',
  tagPlaceholder: '留空使用默认精选模板',
  severityPlaceholder: '留空表示不过滤风险等级',
  bruteDescription: '关闭后不再主动枚举子域名，只使用已有情报。',
} as const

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
