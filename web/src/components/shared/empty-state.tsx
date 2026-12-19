import { InboxIcon, type LucideIcon } from 'lucide-react'
import { cn } from '@/lib/utils'

type EmptyStateProps = {
  title?: React.ReactNode
  description?: React.ReactNode
  /** Icon shown above the title. Defaults to an inbox. */
  icon?: LucideIcon
  /** Optional primary action (button/link) rendered under the copy. */
  action?: React.ReactNode
  className?: string
  titleClassName?: string
}

/**
 * Neutral "no data" placeholder shared by pages, tables and sheets. It is
 * intentionally layout-only: no role/aria-live, so it never competes with a
 * surrounding query announcement.
 */
export function EmptyState({
  title = '暂无数据',
  description,
  icon: Icon = InboxIcon,
  action,
  className,
  titleClassName,
}: EmptyStateProps) {
  return (
    <div
      data-slot='empty-state'
      className={cn(
        'flex flex-col items-center justify-center gap-1.5 rounded-lg border border-dashed px-6 py-12 text-center',
        className
      )}
    >
      <Icon aria-hidden='true' className='size-8 text-muted-foreground/60' />
      <p className={cn('text-sm font-medium', titleClassName)}>{title}</p>
      {description != null && (
        <p className='max-w-sm text-sm text-balance text-muted-foreground'>
          {description}
        </p>
      )}
      {action != null && <div className='mt-2'>{action}</div>}
    </div>
  )
}
