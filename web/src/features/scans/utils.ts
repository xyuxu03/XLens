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

/** 已知的八种持久状态 */
export const SCAN_ALL_STATUSES = [
  'pending',
  'running',
  'pausing',
  'paused',
  'cancelling',
  'completed',
  'failed',
  'cancelled',
] as const

export type ScanKnownStatus = (typeof SCAN_ALL_STATUSES)[number]

/** 除主状态页签之外的状态，用于“更多状态”筛选 */
export const SCAN_MORE_STATUSES = [
  { value: 'pausing', label: '暂停中' },
  { value: 'paused', label: '已暂停' },
  { value: 'cancelling', label: '终止中' },
  { value: 'cancelled', label: '已取消' },
] as const

export type ScanMoreStatus = (typeof SCAN_MORE_STATUSES)[number]['value']

/** 统一状态元数据：页面提示、活跃/终态判定与只读保护集中在这里 */
export type ScanStatusMeta = {
  label: string
  active: boolean
  terminal: boolean
  hint: string
}

const STATUS_META: Record<ScanKnownStatus, ScanStatusMeta> = {
  pending: {
    label: '等待中',
    active: true,
    terminal: false,
    hint: '等待开始执行，可终止任务。',
  },
  running: {
    label: '进行中',
    active: true,
    terminal: false,
    hint: '正在执行，可暂停或终止，已完成的数据会保留。',
  },
  pausing: {
    label: '暂停请求已受理',
    active: true,
    terminal: false,
    hint: '暂停请求已受理，请等待状态变更，避免重复暂停。',
  },
  paused: {
    label: '已暂停',
    active: false,
    terminal: false,
    hint: '已暂停，保留历史进度，可按服务端允许的操作恢复或终止。',
  },
  cancelling: {
    label: '终止请求已受理',
    active: true,
    terminal: false,
    hint: '终止请求已受理，请等待任务结束，避免重复终止。',
  },
  completed: {
    label: '已完成',
    active: false,
    terminal: true,
    hint: '已完成，可查看最终结果、差异与报告。',
  },
  failed: {
    label: '已失败',
    active: false,
    terminal: true,
    hint: '执行失败，请结合错误信息确认是否需要重试。',
  },
  cancelled: {
    label: '已取消',
    active: false,
    terminal: true,
    hint: '已取消，已产生的部分结果仍可查看。',
  },
}

export function isKnownScanStatus(status?: string | null): boolean {
  return !!status && status in STATUS_META
}

/** 未知状态返回安全只读元数据，不猜测可用动作 */
export function scanStatusMeta(status?: string | null): ScanStatusMeta & {
  known: boolean
  value: string
} {
  if (status && status in STATUS_META) {
    return {
      ...STATUS_META[status as ScanKnownStatus],
      known: true,
      value: status,
    }
  }
  return {
    label: status ? `状态暂不可识别（${status}）` : '状态暂不可识别',
    active: false,
    terminal: false,
    hint: '状态暂不可识别，当前仅提供只读查看，请刷新确认。',
    known: false,
    value: status ?? '',
  }
}

/** 展示用的中文状态文案；未知状态不伪装成任何已知状态 */
export function scanStatusLabel(status?: string | null): string {
  return scanStatusMeta(status).label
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

/** 准确目标总数：优先 compact 的 target_count，旧服务回落到 targets 数组长度 */
export function scanTargetCount(scan: {
  target_count?: number
  targets?: string[]
}): number | undefined {
  if (typeof scan.target_count === 'number') return scan.target_count
  if (Array.isArray(scan.targets)) return scan.targets.length
  return undefined
}

/** 目标预览（最多 max 项）：优先 target_preview，旧服务回落到 targets */
export function scanTargetPreview(
  scan: { target_preview?: string[]; targets?: string[] },
  max = 3
): string[] {
  const preview =
    Array.isArray(scan.target_preview) && scan.target_preview.length > 0
      ? scan.target_preview
      : Array.isArray(scan.targets)
        ? scan.targets
        : []
  return preview.slice(0, Math.max(0, max))
}

/**
 * 以准确总数生成目标摘要：预览只展示前几项，剩余数量按权威总数计算，
 * 不把当前加载的 200 项当成全部。
 */
export function targetPreviewSummary(
  preview: string[] | undefined | null,
  total?: number,
  max = 3
): string {
  const list = preview ?? []
  if (!list.length) {
    return typeof total === 'number' && total > 0 ? `共 ${total} 个目标` : '—'
  }
  const shown = list.slice(0, max)
  const remaining =
    typeof total === 'number' && total > shown.length
      ? total - shown.length
      : list.length > max
        ? list.length - max
        : 0
  const text = shown.join('、')
  return remaining > 0 ? `${text} +${remaining}` : text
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

/** 生命周期动作顺序（与界面按钮顺序一致） */
const LIFECYCLE_ACTION_ORDER: readonly ScanLifecycleAction[] = [
  'pause',
  'resume',
  'cancel',
  'retry',
]

const LIFECYCLE_ACTION_SET = new Set<string>(LIFECYCLE_ACTION_ORDER)

export type ScanKnownAction =
  | 'view'
  | 'report'
  | 'results'
  | 'diff'
  | 'events'
  | 'pause'
  | 'resume'
  | 'cancel'
  | 'retry'
  | 'restart'
  | 'delete'

const READ_ACTIONS: readonly ScanKnownAction[] = [
  'view',
  'report',
  'results',
  'diff',
  'events',
]

/** 后端 allowed_actions 与界面共同认可的动作集合 */
export const SCAN_KNOWN_ACTIONS: readonly ScanKnownAction[] = [
  ...READ_ACTIONS,
  'pause',
  'resume',
  'cancel',
  'retry',
  'restart',
  'delete',
]

const MUTATIONS_BY_STATUS: Record<ScanKnownStatus, ScanKnownAction[]> = {
  pending: ['cancel'],
  running: ['pause', 'cancel'],
  pausing: ['cancel'],
  paused: ['resume', 'cancel'],
  cancelling: [],
  failed: ['retry', 'restart', 'delete'],
  completed: ['restart', 'delete'],
  cancelled: ['restart', 'delete'],
}

const KNOWN_ACTION_SET = new Set<string>(SCAN_KNOWN_ACTIONS)
const READ_ACTION_SET = new Set<string>(READ_ACTIONS)

/**
 * 状态可用生命周期操作：与后端状态机一致，避免展示必然失败的动作。
 * - pending: 仅终止（后端不允许暂停尚未开始的任务）
 * - running: 暂停 + 终止
 * - pausing: 不重复暂停，仍可终止
 * - paused: 恢复 + 终止
 * - cancelling: 不重复终止
 * - failed: 重试（重新扫描/删除由动作矩阵处理）
 * - completed / cancelled: 无生命周期动作
 * - 未知状态: 空（只读）
 */
export function lifecycleActionsFor(status: string): ScanLifecycleAction[] {
  if (!isKnownScanStatus(status)) return []
  const mutations = MUTATIONS_BY_STATUS[status as ScanKnownStatus]
  return LIFECYCLE_ACTION_ORDER.filter((action) => mutations.includes(action))
}

/** 按状态推导完整的可用动作（后端 allowed_actions 的本地等价物）。 */
export function actionsForStatus(status: string): string[] {
  const read = [...READ_ACTIONS]
  if (!isKnownScanStatus(status)) return read
  const mutations = MUTATIONS_BY_STATUS[status as ScanKnownStatus]
  return [...read, ...mutations]
}

/** 只有终态任务可以重新扫描 / 删除 */
export function isTerminalStatus(status: string): boolean {
  return status === 'completed' || status === 'failed' || status === 'cancelled'
}

export function isScanLifecycleAction(
  action: string
): action is ScanLifecycleAction {
  return LIFECYCLE_ACTION_SET.has(action)
}

function dedupeActions(actions: string[]): ScanKnownAction[] {
  const out: ScanKnownAction[] = []
  const seen = new Set<string>()
  for (const action of actions) {
    if (!KNOWN_ACTION_SET.has(action) || seen.has(action)) continue
    seen.add(action)
    out.push(action as ScanKnownAction)
  }
  return out
}

/**
 * 任务的可用动作。优先使用后端下发的 allowed_actions（过滤未知项），
 * 缺失时回落到本地状态矩阵；canWrite=false 或未知状态只保留只读动作。
 */
export function actionsForScan(
  scan: Pick<Api.Scan.Scan, 'status' | 'allowed_actions'>,
  canWrite = true
): ScanKnownAction[] {
  if (Array.isArray(scan.allowed_actions)) {
    const filtered = dedupeActions(scan.allowed_actions)
    return canWrite
      ? filtered
      : filtered.filter((action) => READ_ACTION_SET.has(action))
  }
  const read = [...READ_ACTIONS]
  if (!canWrite) return read
  if (!isKnownScanStatus(scan.status)) return read
  const mutations = MUTATIONS_BY_STATUS[scan.status as ScanKnownStatus]
  return [...read, ...mutations]
}

/** 结合 allowed_actions 的生命周期动作（保留后端/状态矩阵顺序） */
export function lifecycleActionsForScan(
  scan: Pick<Api.Scan.Scan, 'status' | 'allowed_actions'>,
  canWrite = true
): ScanLifecycleAction[] {
  const allowed = new Set<string>(actionsForScan(scan, canWrite))
  return LIFECYCLE_ACTION_ORDER.filter((action) => allowed.has(action))
}

export function scanAllowsAction(
  scan: Pick<Api.Scan.Scan, 'status' | 'allowed_actions'>,
  action: ScanKnownAction,
  canWrite = true
): boolean {
  return actionsForScan(scan, canWrite).includes(action)
}
