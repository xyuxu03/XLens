import { RotateCcwIcon } from 'lucide-react'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import { ActiveFilterChips, type FilterChip } from './active-filter-chips'

type FilterBarProps = React.ComponentProps<'div'> & {
  /** Filter controls (inputs, selects, ...). */
  children: React.ReactNode
  /** Currently active filters, rendered as removable chips below the controls. */
  filters?: FilterChip[]
  /** Optional "clear everything" action for the chips row. */
  onClearAll?: () => void
  clearAllLabel?: string
  /** Optional reset action for the whole filter bar. */
  onReset?: () => void
  resetLabel?: string
}

/**
 * Layout for a row of filter controls with an optional reset button and the
 * active-filter chips underneath.
 */
export function FilterBar({
  children,
  filters,
  onClearAll,
  clearAllLabel,
  onReset,
  resetLabel = 'Reset',
  className,
  ...props
}: FilterBarProps) {
  return (
    <div className={cn('flex flex-col gap-2', className)} {...props}>
      <div className='flex flex-wrap items-center gap-2'>
        {children}
        {onReset && (
          <Button variant='ghost' size='sm' onClick={onReset}>
            <RotateCcwIcon aria-hidden='true' />
            {resetLabel}
          </Button>
        )}
      </div>
      {filters && filters.length > 0 && (
        <ActiveFilterChips
          filters={filters}
          onClearAll={onClearAll}
          clearAllLabel={clearAllLabel}
        />
      )}
    </div>
  )
}
