import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'

type BulkActionBarProps = React.ComponentProps<'div'> & {
  /** Number of selected rows; the bar renders nothing when this is 0. */
  selectedCount: number
  onClearSelection?: () => void
  clearLabel?: string
  /** Optional hint, e.g. when the selection spans multiple pages. */
  notice?: React.ReactNode
  /** Bulk action buttons. */
  children?: React.ReactNode
}

/**
 * Floating action bar for bulk table operations. Shows the selection count
 * (announced via a status live region), the actions, an optional cross-page
 * notice and a clear-selection button.
 */
export function BulkActionBar({
  selectedCount,
  onClearSelection,
  clearLabel = '取消选择',
  notice,
  children,
  className,
  ...props
}: BulkActionBarProps) {
  if (selectedCount <= 0) return null

  return (
    <div
      className={cn(
        'fixed inset-x-0 bottom-4 z-40 flex justify-center px-4',
        className
      )}
      {...props}
    >
      <div className='flex flex-wrap items-center gap-3 rounded-lg border bg-popover p-2 shadow-lg'>
        <span role='status' className='px-2 text-sm font-medium tabular-nums'>
          已选 {selectedCount} 项
        </span>
        {notice && (
          <span className='max-w-80 text-xs text-muted-foreground'>
            {notice}
          </span>
        )}
        {children}
        {onClearSelection && (
          <Button variant='ghost' size='sm' onClick={onClearSelection}>
            {clearLabel}
          </Button>
        )}
      </div>
    </div>
  )
}
