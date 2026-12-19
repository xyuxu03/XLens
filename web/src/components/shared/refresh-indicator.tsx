import { Loader2Icon } from 'lucide-react'
import { cn } from '@/lib/utils'

type RefreshIndicatorProps = {
  /** Hides the indicator when false; the parent keeps its own min-height. */
  active?: boolean
  label?: string
  className?: string
}

/**
 * Lightweight "still working" affordance for background refetches. It is
 * announced politely and never blocks or unmounts the content it sits next to.
 */
export function RefreshIndicator({
  active = true,
  label = '正在刷新…',
  className,
}: RefreshIndicatorProps) {
  if (!active) return null

  return (
    <span
      data-slot='refresh-indicator'
      role='status'
      aria-live='polite'
      className={cn(
        'inline-flex items-center gap-1.5 text-xs text-muted-foreground',
        className
      )}
    >
      <Loader2Icon aria-hidden='true' className='size-3 animate-spin' />
      <span>{label}</span>
    </span>
  )
}
