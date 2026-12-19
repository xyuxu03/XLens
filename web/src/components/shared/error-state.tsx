import { CircleAlertIcon, RotateCcwIcon } from 'lucide-react'
import { cn } from '@/lib/utils'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { getErrorMessage } from './error-message'

type ErrorStateProps = {
  error?: unknown
  title?: string
  retryLabel?: string
  onRetry?: () => void
  /**
   * Compact renders a single-line, non-blocking bar for pages that keep stale
   * data visible while a background refresh fails.
   */
  compact?: boolean
  className?: string
}

/**
 * Destructive alert used for failed queries. The retry button is only rendered
 * when a handler is provided, which keeps read-only views clean.
 */
export function ErrorState({
  error,
  title = '数据加载失败',
  retryLabel = '重试',
  onRetry,
  compact = false,
  className,
}: ErrorStateProps) {
  const message = getErrorMessage(error) || '请检查网络连接后重试。'

  if (compact) {
    return (
      <Alert
        variant='destructive'
        data-slot='error-state'
        data-compact='true'
        className={cn(
          'flex items-center gap-3 px-3 py-2 text-xs',
          'has-[>svg]:grid-cols-[calc(var(--spacing)*3)_1fr_auto]',
          className
        )}
      >
        <CircleAlertIcon aria-hidden='true' />
        <AlertDescription className='min-w-0 text-xs'>
          <span className='break-words'>{message}</span>
        </AlertDescription>
        {onRetry ? (
          <Button type='button' variant='outline' size='sm' onClick={onRetry}>
            <RotateCcwIcon aria-hidden='true' />
            {retryLabel}
          </Button>
        ) : null}
      </Alert>
    )
  }

  return (
    <Alert variant='destructive' data-slot='error-state' className={className}>
      <CircleAlertIcon aria-hidden='true' />
      <AlertTitle>{title}</AlertTitle>
      <AlertDescription className='flex flex-col items-start gap-2'>
        <span className='break-words'>{message}</span>
        {onRetry ? (
          <Button type='button' variant='outline' size='sm' onClick={onRetry}>
            <RotateCcwIcon aria-hidden='true' />
            {retryLabel}
          </Button>
        ) : null}
      </AlertDescription>
    </Alert>
  )
}
