import { XIcon } from 'lucide-react'
import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'

export interface FilterChip {
  /** Stable identifier, also used for the remove button's accessible name when `label` is not a string. */
  id: string
  /** Chip content, usually `Field: value`. */
  label: React.ReactNode
  /** Called when this chip's remove button is activated. */
  onRemove: () => void
}

type ActiveFilterChipsProps = React.ComponentProps<'div'> & {
  filters: FilterChip[]
  /** Optional "clear everything" action, shown when more than one chip is active. */
  onClearAll?: () => void
  clearAllLabel?: string
}

function chipName(label: React.ReactNode, id: string) {
  return typeof label === 'string' ? label : id
}

/** Row of removable chips for the filters currently applied to a view. */
export function ActiveFilterChips({
  filters,
  onClearAll,
  clearAllLabel = 'Clear all',
  className,
  ...props
}: ActiveFilterChipsProps) {
  if (filters.length === 0) return null

  return (
    <div
      role='group'
      aria-label='Active filters'
      className={cn('flex flex-wrap items-center gap-2', className)}
      {...props}
    >
      {filters.map((filter) => (
        <Badge
          key={filter.id}
          variant='outline'
          className='gap-1 rounded-md py-1 ps-2.5 pe-1 font-normal'
        >
          <span className='max-w-60 truncate'>{filter.label}</span>
          <button
            type='button'
            aria-label={`Remove filter: ${chipName(filter.label, filter.id)}`}
            onClick={filter.onRemove}
            className='inline-flex size-6 shrink-0 items-center justify-center rounded-xs text-muted-foreground transition-colors hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none'
          >
            <XIcon aria-hidden='true' className='size-3.5' />
          </button>
        </Badge>
      ))}
      {onClearAll && filters.length > 1 && (
        <Button
          variant='ghost'
          size='sm'
          className='h-7 px-2 text-muted-foreground'
          onClick={onClearAll}
        >
          {clearAllLabel}
        </Button>
      )}
    </div>
  )
}
