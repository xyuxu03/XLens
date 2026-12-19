import { cn } from '@/lib/utils'
import { Skeleton } from '@/components/ui/skeleton'

type PageSkeletonProps = {
  /** Number of content rows below the summary cards. */
  rows?: number
  /** Accessible loading label announced by screen readers. */
  label?: string
  /** Renders the KPI card strip. Disable for dense, table-style pages. */
  showCards?: boolean
  className?: string
}

const CARD_COUNT = 4

/**
 * Full-page placeholder for routes whose header + KPI strip + content are still
 * loading. Heights mirror the real layout closely enough to avoid a visible
 * jump when the data lands.
 */
export function PageSkeleton({
  rows = 4,
  label = '正在加载',
  showCards = true,
  className,
}: PageSkeletonProps) {
  return (
    <div
      data-slot='page-skeleton'
      role='status'
      aria-busy='true'
      className={cn('flex w-full flex-col gap-6 p-4 sm:p-6', className)}
    >
      <span className='sr-only'>{label}</span>
      <div className='flex flex-col gap-2'>
        <Skeleton className='h-7 w-56 max-w-full' />
        <Skeleton className='h-4 w-80 max-w-full' />
      </div>
      {showCards ? (
        <div className='grid gap-3 sm:grid-cols-2 xl:grid-cols-4'>
          {Array.from({ length: CARD_COUNT }, (_, index) => (
            <Skeleton key={index} className='h-24 rounded-xl' />
          ))}
        </div>
      ) : null}
      <div className='flex flex-col gap-2'>
        {Array.from({ length: rows }, (_, index) => (
          <Skeleton key={index} className='h-12 w-full' />
        ))}
      </div>
    </div>
  )
}
