import { cn } from '@/lib/utils'
import { Skeleton } from '@/components/ui/skeleton'

type ChartSkeletonProps = {
  /** Number of bars/segments in the plot area. */
  bars?: number
  /** Renders a faux legend under the plot. */
  showLegend?: boolean
  className?: string
}

const BAR_HEIGHTS = [
  'h-1/3',
  'h-2/3',
  'h-1/2',
  'h-4/5',
  'h-2/5',
  'h-3/4',
  'h-1/2',
  'h-5/6',
] as const

/**
 * Chart placeholder with a plot area and optional legend. Bars use percentages
 * so the skeleton scales with the card instead of assuming a fixed height.
 */
export function ChartSkeleton({
  bars = 8,
  showLegend = true,
  className,
}: ChartSkeletonProps) {
  return (
    <div
      data-slot='chart-skeleton'
      aria-hidden='true'
      className={cn(
        'flex flex-col gap-4 rounded-xl border bg-card p-4 shadow-sm',
        className
      )}
    >
      <div className='flex items-center justify-between gap-3'>
        <Skeleton className='h-5 w-36' />
        <Skeleton className='h-7 w-24' />
      </div>
      <div className='flex h-40 items-end gap-2'>
        {Array.from({ length: bars }, (_, index) => (
          <Skeleton
            key={index}
            className={cn(
              'flex-1 rounded-t-sm',
              BAR_HEIGHTS[index % BAR_HEIGHTS.length]
            )}
          />
        ))}
      </div>
      {showLegend ? (
        <div className='flex flex-wrap items-center gap-4'>
          {Array.from({ length: 3 }, (_, index) => (
            <Skeleton key={index} className='h-3 w-16' />
          ))}
        </div>
      ) : null}
    </div>
  )
}
