import { cn } from '@/lib/utils'
import { Skeleton } from '@/components/ui/skeleton'
import { EmptyState } from './empty-state'
import { ErrorState } from './error-state'
import { RefreshIndicator } from './refresh-indicator'

type QueryStateProps = {
  isLoading?: boolean
  isError?: boolean
  /** Error used for the message; strings and `Error` objects are supported. */
  error?: unknown
  isEmpty?: boolean
  emptyTitle?: string
  emptyDescription?: React.ReactNode
  errorTitle?: string
  retryLabel?: string
  onRetry?: () => void
  /** Custom skeleton shown while loading; defaults to three placeholder rows. */
  loading?: React.ReactNode
  /** Shows a lightweight, non-blocking refresh hint above the children. */
  isFetching?: boolean
  refreshingLabel?: string
  className?: string
  /** Content rendered when the query is neither loading, errored nor empty. */
  children?: React.ReactNode
}

/**
 * Shared render switch for query results: skeleton while loading, an error
 * alert with retry on failure, an empty state when there is no data, and the
 * children otherwise.
 *
 * Background refreshes keep the previous children mounted and only add a polite
 * refresh indicator, so pagination/filters never flash the full skeleton.
 */
export function QueryState({
  isLoading = false,
  isError = false,
  error,
  isEmpty = false,
  emptyTitle = '暂无数据',
  emptyDescription,
  errorTitle = '数据加载失败',
  retryLabel = '重试',
  onRetry,
  loading,
  isFetching = false,
  refreshingLabel = '正在刷新…',
  className,
  children,
}: QueryStateProps) {
  if (isLoading) {
    return (
      <div
        role='status'
        data-slot='query-state-loading'
        className={cn('space-y-2', className)}
      >
        {loading ?? (
          <>
            <Skeleton className='h-12 w-full' />
            <Skeleton className='h-12 w-full' />
            <Skeleton className='h-12 w-full' />
          </>
        )}
        <span className='sr-only'>正在加载</span>
      </div>
    )
  }

  if (isError) {
    return (
      <ErrorState
        className={className}
        error={error}
        title={errorTitle}
        retryLabel={retryLabel}
        onRetry={onRetry}
      />
    )
  }

  if (isEmpty) {
    return (
      <EmptyState
        className={className}
        title={emptyTitle}
        description={emptyDescription}
      />
    )
  }

  return (
    <>
      {isFetching ? (
        <RefreshIndicator label={refreshingLabel} className='mb-2' />
      ) : null}
      {children}
    </>
  )
}
