import { CircleAlertIcon, InboxIcon, RotateCcwIcon } from 'lucide-react'
import { cn } from '@/lib/utils'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'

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
  className?: string
  /** Content rendered when the query is neither loading, errored nor empty. */
  children?: React.ReactNode
}

function getErrorMessage(error: unknown): string | undefined {
  if (!error) return undefined
  if (typeof error === 'string') return error
  if (error instanceof Error && error.message) return error.message
  if (
    typeof error === 'object' &&
    'message' in error &&
    typeof (error as { message: unknown }).message === 'string'
  ) {
    return (error as { message: string }).message
  }
  return undefined
}

/**
 * Shared render switch for query results: skeleton while loading, an error
 * alert with retry on failure, an empty state when there is no data, and the
 * children otherwise.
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
    const message = getErrorMessage(error)
    return (
      <Alert
        variant='destructive'
        data-slot='query-state-error'
        className={className}
      >
        <CircleAlertIcon />
        <AlertTitle>{errorTitle}</AlertTitle>
        <AlertDescription className='flex flex-col items-start gap-2'>
          {message && <span className='break-words'>{message}</span>}
          {onRetry && (
            <Button variant='outline' size='sm' onClick={onRetry}>
              <RotateCcwIcon aria-hidden='true' />
              {retryLabel}
            </Button>
          )}
        </AlertDescription>
      </Alert>
    )
  }

  if (isEmpty) {
    return (
      <div
        data-slot='query-state-empty'
        className={cn(
          'flex flex-col items-center justify-center gap-1.5 rounded-lg border border-dashed px-6 py-12 text-center',
          className
        )}
      >
        <InboxIcon
          aria-hidden='true'
          className='size-8 text-muted-foreground/60'
        />
        <p className='text-sm font-medium'>{emptyTitle}</p>
        {emptyDescription != null && (
          <p className='max-w-sm text-sm text-balance text-muted-foreground'>
            {emptyDescription}
          </p>
        )}
      </div>
    )
  }

  return <>{children}</>
}
