import { cva, type VariantProps } from 'class-variance-authority'
import {
  CircleCheckIcon,
  CircleDashedIcon,
  CircleOffIcon,
  CirclePauseIcon,
  CircleSlashIcon,
  CircleXIcon,
  ClockIcon,
  LoaderCircleIcon,
  type LucideIcon,
} from 'lucide-react'
import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'

/** Lifecycle statuses of a scan job. */
export type ScanStatus =
  | 'pending'
  | 'running'
  | 'pausing'
  | 'paused'
  | 'cancelling'
  | 'completed'
  | 'failed'
  | 'cancelled'

/** Generic on/off status (schedules, endpoints, policies, ...). */
export type EnabledStatus = 'enabled' | 'disabled'

const statusTone = cva('', {
  variants: {
    tone: {
      success: 'border-success/25 bg-success/10 text-success',
      info: 'border-info/25 bg-info/10 text-info',
      warning: 'border-warning/25 bg-warning/10 text-warning',
      destructive: 'border-destructive/25 bg-destructive/10 text-destructive',
      neutral: 'bg-muted text-muted-foreground',
    },
  },
  defaultVariants: { tone: 'neutral' },
})

type Tone = NonNullable<VariantProps<typeof statusTone>['tone']>

interface StatusMeta {
  label: string
  icon: LucideIcon
  tone: Tone
  spin?: boolean
}

const STATUS_META: Record<string, StatusMeta> = {
  pending: { label: '等待中', icon: ClockIcon, tone: 'neutral' },
  running: {
    label: '运行中',
    icon: LoaderCircleIcon,
    tone: 'info',
    spin: true,
  },
  pausing: { label: '暂停中', icon: CirclePauseIcon, tone: 'info' },
  paused: { label: '已暂停', icon: CirclePauseIcon, tone: 'warning' },
  cancelling: {
    label: '取消中',
    icon: LoaderCircleIcon,
    tone: 'warning',
    spin: true,
  },
  completed: { label: '已完成', icon: CircleCheckIcon, tone: 'success' },
  done: { label: '已完成', icon: CircleCheckIcon, tone: 'success' },
  failed: { label: '失败', icon: CircleXIcon, tone: 'destructive' },
  cancelled: { label: '已取消', icon: CircleSlashIcon, tone: 'neutral' },
  stopped: { label: '已停止', icon: CircleSlashIcon, tone: 'neutral' },
  enabled: { label: '已启用', icon: CircleCheckIcon, tone: 'success' },
  disabled: { label: '已停用', icon: CircleOffIcon, tone: 'neutral' },
}

function humanizeStatus(status: string) {
  return status.trim() || '未知'
}

type StatusBadgeProps = React.ComponentProps<typeof Badge> & {
  /** Status key. Known scan/toggle statuses get icon + tone; unknown values fall back to a neutral badge with the humanized value. */
  status: string
}

/**
 * Status badge with an icon and a text label, so state is never conveyed by
 * color alone.
 */
export function StatusBadge({ status, className, ...props }: StatusBadgeProps) {
  const meta = STATUS_META[status.trim().toLowerCase()] ?? {
    label: humanizeStatus(status),
    icon: CircleDashedIcon,
    tone: 'neutral' as const,
  }
  const Icon = meta.icon

  return (
    <Badge
      variant='outline'
      data-status={status}
      className={cn(statusTone({ tone: meta.tone }), className)}
      {...props}
    >
      <Icon aria-hidden='true' className={cn(meta.spin && 'animate-spin')} />
      {meta.label}
    </Badge>
  )
}
