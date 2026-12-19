import { type CSSProperties } from 'react'
import { cn } from '@/lib/utils'
import { Skeleton } from '@/components/ui/skeleton'
import {
  TABLE_DENSITY_STYLES,
  TABLE_ROW_HEIGHT,
  type TableDensity,
} from '@/components/data-table/table-density'

type TableSkeletonProps = {
  /** Placeholder rows. Keep this bounded; it is a placeholder, not a dataset. */
  rows?: number
  columns?: number
  /** Matches the density of the table that will replace the skeleton. */
  density?: TableDensity
  /** Hide the faux header when the skeleton sits below a real header. */
  showHeader?: boolean
  label?: string
  className?: string
}

const CELL_WIDTHS = [
  'w-3/4',
  'w-1/2',
  'w-2/3',
  'w-1/3',
  'w-3/5',
  'w-1/2',
] as const

/**
 * Dense table placeholder for pages that render their own table chrome. Row
 * heights come from the shared density scale so the swap to real rows does not
 * shift the page (CLS).
 */
export function TableSkeleton({
  rows = 8,
  columns = 5,
  density = 'default',
  showHeader = true,
  label = '正在加载表格数据',
  className,
}: TableSkeletonProps) {
  const densityStyles = TABLE_DENSITY_STYLES[density]
  const rowHeight = TABLE_ROW_HEIGHT[density]

  return (
    <div
      data-slot='table-skeleton'
      role='status'
      aria-busy='true'
      data-density={density}
      className={cn(
        'w-full overflow-hidden rounded-md border bg-card',
        className
      )}
      style={{ '--table-row-height': `${rowHeight}px` } as CSSProperties}
    >
      <span className='sr-only'>{label}</span>
      {showHeader ? (
        <div
          className={cn(
            'flex items-center gap-4 border-b bg-muted/40',
            densityStyles.header
          )}
        >
          {Array.from({ length: columns }, (_, index) => (
            <div key={index} className='flex-1'>
              <Skeleton className='h-3.5 w-20 max-w-full' />
            </div>
          ))}
        </div>
      ) : null}
      <div className='flex flex-col'>
        {Array.from({ length: rows }, (_, rowIndex) => (
          <div
            key={rowIndex}
            className={cn(
              'flex items-center gap-4 border-b last:border-b-0',
              densityStyles.cell
            )}
            style={{ minHeight: 'var(--table-row-height)' }}
          >
            {Array.from({ length: columns }, (_, columnIndex) => (
              <div key={columnIndex} className='min-w-0 flex-1'>
                <Skeleton
                  className={cn(
                    'h-4 max-w-full',
                    CELL_WIDTHS[(rowIndex + columnIndex) % CELL_WIDTHS.length]
                  )}
                />
              </div>
            ))}
          </div>
        ))}
      </div>
    </div>
  )
}
