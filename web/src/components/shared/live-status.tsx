import { RefreshCw } from 'lucide-react'
import type { RealtimeState } from '@/lib/realtime/connection'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'

type LiveStatusState = RealtimeState | 'paused'

const STATE_COPY: Record<
  LiveStatusState,
  { label: string; tone: string; dot: string }
> = {
  disabled: {
    label: '未启用实时',
    tone: 'text-muted-foreground',
    dot: 'bg-muted-foreground/50',
  },
  connecting: {
    label: '正在连接',
    tone: 'text-muted-foreground',
    dot: 'bg-warning animate-pulse',
  },
  live: { label: '实时', tone: 'text-success', dot: 'bg-success' },
  reconnecting: {
    label: '正在重连',
    tone: 'text-warning',
    dot: 'bg-warning animate-pulse',
  },
  polling: {
    label: '已切换到定时刷新',
    tone: 'text-warning',
    dot: 'bg-warning',
  },
  offline: {
    label: '离线',
    tone: 'text-muted-foreground',
    dot: 'bg-muted-foreground',
  },
  hidden: {
    label: '后台暂停同步',
    tone: 'text-muted-foreground',
    dot: 'bg-muted-foreground',
  },
  stale: { label: '数据待核对', tone: 'text-warning', dot: 'bg-warning' },
  forbidden: {
    label: '访问已失效',
    tone: 'text-destructive',
    dot: 'bg-destructive',
  },
  unsupported: {
    label: '实时不可用',
    tone: 'text-muted-foreground',
    dot: 'bg-muted-foreground/50',
  },
  settled: { label: '已同步', tone: 'text-success', dot: 'bg-success' },
  paused: {
    label: '已暂停 · 低频同步',
    tone: 'text-warning',
    dot: 'bg-warning',
  },
}

function formatSyncTime(value: number | null): string {
  if (!value) return '尚未同步'
  return new Date(value).toLocaleTimeString('zh-CN', { hour12: false })
}

type LiveStatusProps = {
  state: LiveStatusState
  lastSyncedAt?: number | null
  onRetry?: () => void
  className?: string
}

/**
 * Low-interference connection status marker. Connection state is separate
 * from task status and only shows "live" once the stream handshake succeeded.
 */
export function LiveStatus({
  state,
  lastSyncedAt = null,
  onRetry,
  className,
}: LiveStatusProps) {
  const copy = STATE_COPY[state as LiveStatusState] ?? STATE_COPY.unsupported
  const synced = formatSyncTime(lastSyncedAt)
  const canRetry =
    Boolean(onRetry) &&
    (state === 'polling' ||
      state === 'stale' ||
      state === 'reconnecting' ||
      state === 'offline')

  return (
    <span
      data-slot='live-status'
      data-state={state}
      role='status'
      aria-live='polite'
      title={`实时连接状态：${copy.label} · 最后同步时间：${synced}`}
      className={cn(
        'inline-flex items-center gap-1.5 rounded-full border bg-background/70 px-2 py-0.5 text-xs',
        copy.tone,
        className
      )}
    >
      <span
        className={cn('size-1.5 rounded-full', copy.dot)}
        aria-hidden='true'
      />
      <span>{copy.label}</span>
      {state === 'live' ? (
        <span className='text-muted-foreground tabular-nums'>· {synced}</span>
      ) : state === 'reconnecting' || state === 'polling' ? (
        <span className='text-muted-foreground tabular-nums'>· {synced}</span>
      ) : null}
      {canRetry ? (
        <Button
          type='button'
          variant='ghost'
          size='sm'
          className='h-5 px-1 text-xs'
          onClick={onRetry}
        >
          <RefreshCw aria-hidden='true' className='size-3' />
          重试
        </Button>
      ) : null}
    </span>
  )
}
