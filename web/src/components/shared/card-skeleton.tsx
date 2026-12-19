import { cn } from '@/lib/utils'
import { Skeleton } from '@/components/ui/skeleton'

type CardSkeletonProps = {
  /** Number of body lines below the title. */
  lines?: number
  /** Adds a footer strip, mirroring cards with actions. */
  withFooter?: boolean
  className?: string
}

/**
 * Placeholder for a single card: title, optional description lines and an
 * optional footer. Use several inside a grid to stand in for a card list.
 */
export function CardSkeleton({
  lines = 3,
  withFooter = false,
  className,
}: CardSkeletonProps) {
  return (
    <div
      data-slot='card-skeleton'
      aria-hidden='true'
      className={cn(
        'flex flex-col gap-4 rounded-xl border bg-card p-4 shadow-sm',
        className
      )}
    >
      <div className='flex items-center justify-between gap-3'>
        <Skeleton className='h-5 w-40 max-w-full' />
        <Skeleton className='h-6 w-14 rounded-full' />
      </div>
      <div className='flex flex-col gap-2'>
        {Array.from({ length: lines }, (_, index) => (
          <Skeleton
            key={index}
            className={cn('h-3.5', index % 3 === 2 ? 'w-2/3' : 'w-full')}
          />
        ))}
      </div>
      {withFooter ? (
        <div className='flex items-center gap-2 border-t pt-3'>
          <Skeleton className='h-8 w-20' />
          <Skeleton className='h-8 w-20' />
        </div>
      ) : null}
    </div>
  )
}
