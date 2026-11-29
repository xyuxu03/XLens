export const AI_TABS = [
  'chat',
  'runs',
  'insights',
  'actions',
  'candidates',
  'settings',
] as const
export type AITab = (typeof AI_TABS)[number]

export type AITone = 'success' | 'warning' | 'destructive' | 'info' | 'neutral'

export const RUN_STATUS_META: Record<string, { label: string; tone: AITone }> =
  {
    pending: { label: '等待中', tone: 'neutral' },
    running: { label: '运行中', tone: 'info' },
    waiting_approval: { label: '待审批', tone: 'warning' },
    waiting_action: { label: '待动作', tone: 'warning' },
    completed: { label: '已完成', tone: 'success' },
    failed: { label: '失败', tone: 'destructive' },
    cancelled: { label: '已取消', tone: 'neutral' },
    interrupted: { label: '已中断', tone: 'warning' },
  }

export const ACTION_STATUS_META: Record<
  string,
  { label: string; tone: AITone }
> = {
  proposed: { label: '待审批', tone: 'warning' },
  approved: { label: '已批准', tone: 'info' },
  running: { label: '执行中', tone: 'info' },
  done: { label: '已完成', tone: 'success' },
  failed: { label: '失败', tone: 'destructive' },
  rejected: { label: '已拒绝', tone: 'neutral' },
  cancelled: { label: '已取消', tone: 'neutral' },
}

export const RUN_MODE_LABELS: Record<string, string> = {
  analyze: '资产分析',
  assist: '辅助执行',
}

export function runStatusMeta(status: string) {
  return RUN_STATUS_META[status] ?? { label: status, tone: 'neutral' as const }
}

export function actionStatusMeta(status: string) {
  return (
    ACTION_STATUS_META[status] ?? { label: status, tone: 'neutral' as const }
  )
}

/** token 数量：1.2K / 3.4M */
export function formatTokens(value?: number | null): string {
  if (value === null || value === undefined) return '—'
  if (value >= 1e6) return `${(value / 1e6).toFixed(1)}M`
  if (value >= 1e3) return `${(value / 1e3).toFixed(1)}K`
  return String(value)
}

/** 当前状态是否仍可取消 */
export function isRunActive(status: string): boolean {
  return ['pending', 'running', 'waiting_approval', 'waiting_action'].includes(
    status
  )
}

/** 审批动作是否可批准/拒绝 */
export function isActionPending(status: string): boolean {
  return status === 'proposed'
}
