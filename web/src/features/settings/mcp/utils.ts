/**
 * MCP 中心：Tab 定义、Token 状态与调用日志（audit detail JSON）的展示辅助。
 *
 * `audit` 表的 `detail` 是后端写死的结构化 JSON（outcome / duration_ms /
 * transport / session_id / reason / params_sha256 / project_id），这里只做
 * 安全解析与文案映射，不假设字段一定存在。
 */

export const MCP_TABS = ['connect', 'keys', 'tools', 'calls'] as const
export type MCPTab = (typeof MCP_TABS)[number]

export const MCP_TAB_LABELS: Record<MCPTab, string> = {
  connect: '接入',
  keys: '密钥管理',
  tools: '工具策略',
  calls: '调用日志',
}

export type BadgeVariant = 'default' | 'secondary' | 'destructive' | 'outline'

/** 审计动作：MCP 工具调用 */
export const MCP_CALL_ACTION = 'mcp_tool_call'

/** 调用日志导出的条数上限 */
export const MCP_EXPORT_LIMIT = 10_000

const EXPORT_BATCH_SIZE = 200

function pad(value: number) {
  return String(value).padStart(2, '0')
}

/** ISO → `datetime-local` 输入值（本地时区） */
export function toDateTimeLocal(iso?: string | null): string {
  if (!iso) return ''
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return ''
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(
    date.getDate()
  )}T${pad(date.getHours())}:${pad(date.getMinutes())}`
}

/** `datetime-local` 输入值 → ISO；空值或非法时间返回 undefined */
export function fromDateTimeLocal(value: string): string | undefined {
  if (!value) return undefined
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return undefined
  return date.toISOString()
}

export type TokenStatus = 'disabled' | 'expired' | 'active'

export const TOKEN_STATUS_META: Record<
  TokenStatus,
  { label: string; variant: BadgeVariant; className?: string }
> = {
  disabled: { label: '已停用', variant: 'outline' },
  expired: { label: '已过期', variant: 'destructive' },
  active: { label: '有效', variant: 'secondary', className: 'text-success' },
}

/** 停用优先于过期：停用的 Token 即使未过期也不可用 */
export function tokenStatus(
  token: Api.MCP.TokenRow,
  now: number = Date.now()
): TokenStatus {
  if (token.disabled) return 'disabled'
  if (token.expires_at) {
    const expires = new Date(token.expires_at).getTime()
    if (!Number.isNaN(expires) && expires <= now) return 'expired'
  }
  return 'active'
}

/**
 * Token 的工具限制文案：`null` / `undefined` 表示不限制（全部工具），
 * 空数组表示禁止调用任何工具。
 */
export function tokenToolsLabel(token: Api.MCP.TokenRow): string {
  const tools = token.allowed_tools
  if (tools == null) return '不限制工具'
  if (tools.length === 0) return '禁止调用任何工具'
  return `限制 ${tools.length} 个工具`
}

/** 后端 `audit.ToolCallDetail` 的前端镜像（全部字段可选，旧记录可能缺字段） */
export type MCPCallDetail = {
  outcome?: string
  duration_ms?: number
  transport?: string
  session_id?: string
  reason?: string
  params_sha256?: string
  project_id?: string
}

/** 解析 audit detail；非法 JSON 或非对象返回 null */
export function parseCallDetail(detail?: string | null): MCPCallDetail | null {
  if (!detail) return null
  try {
    const parsed: unknown = JSON.parse(detail)
    if (typeof parsed !== 'object' || parsed === null || Array.isArray(parsed))
      return null
    return parsed as MCPCallDetail
  } catch {
    return null
  }
}

export const OUTCOME_META: Record<
  string,
  { label: string; variant: BadgeVariant; className?: string }
> = {
  success: { label: '成功', variant: 'secondary', className: 'text-success' },
  denied: { label: '已拒绝', variant: 'destructive' },
  error: { label: '失败', variant: 'destructive' },
}

export function outcomeMeta(outcome?: string): {
  label: string
  variant: BadgeVariant
  className?: string
} {
  if (!outcome) return { label: '—', variant: 'outline' }
  return OUTCOME_META[outcome] ?? { label: outcome, variant: 'outline' }
}

export const CALL_RANGE_OPTIONS = [
  { value: 'all', label: '全部时间' },
  { value: '24h', label: '近 24 小时' },
  { value: '7d', label: '近 7 天' },
  { value: '30d', label: '近 30 天' },
] as const

export type CallRange = (typeof CALL_RANGE_OPTIONS)[number]['value']

const RANGE_HOURS: Record<Exclude<CallRange, 'all'>, number> = {
  '24h': 24,
  '7d': 7 * 24,
  '30d': 30 * 24,
}

/** 时间范围 → RFC3339 `since`；全部时间返回 undefined */
export function rangeSince(range: CallRange): string | undefined {
  if (range === 'all') return undefined
  return new Date(Date.now() - RANGE_HOURS[range] * 3_600_000).toISOString()
}

export type CallFilters = {
  tool: string
  actor: string
  range: CallRange
}

export const EMPTY_CALL_FILTERS: CallFilters = {
  tool: '',
  actor: '',
  range: 'all',
}

/**
 * 调用日志导出：按 `limit` 分页拉取全部命中记录，最多 `MCP_EXPORT_LIMIT` 条。
 * 返回时间正序之外的原始顺序（后端按时间倒序），并保证每次请求都不超过单页上限。
 */
export async function collectCallLogs(
  params: Api.Audit.ListParams,
  fetchPage: (
    pageParams: Api.Audit.ListParams
  ) => Promise<Api.Audit.ListResponse>
): Promise<Api.Audit.LogEntry[]> {
  const collected: Api.Audit.LogEntry[] = []
  let offset = params.offset ?? 0

  while (collected.length < MCP_EXPORT_LIMIT) {
    const limit = Math.min(
      EXPORT_BATCH_SIZE,
      MCP_EXPORT_LIMIT - collected.length
    )
    const page = await fetchPage({ ...params, limit, offset })
    const items = page.items ?? []
    collected.push(...items)
    if (items.length < limit) break
    if (typeof page.total === 'number' && collected.length >= page.total) break
    offset += items.length
  }

  return collected.slice(0, MCP_EXPORT_LIMIT)
}
