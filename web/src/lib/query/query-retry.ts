import { AxiosError } from 'axios'
import { ApiError, isRequestCanceled } from '@/api/errors'

/** Statuses that will not succeed on retry (auth/validation/not found). */
const NON_RETRYABLE_STATUSES = new Set([400, 401, 403, 404, 409, 422])

/**
 * Global React Query retry policy.
 *
 * Aborted requests never retry. Client errors surface immediately; only
 * transient failures retry (twice in production, never in development where
 * fast feedback matters more).
 */
export function shouldRetryQuery(
  failureCount: number,
  error: unknown
): boolean {
  if (isRequestCanceled(error)) return false

  const status =
    error instanceof AxiosError
      ? error.response?.status
      : error instanceof ApiError
        ? error.status
        : undefined

  if (status !== undefined && NON_RETRYABLE_STATUSES.has(status)) return false

  return failureCount < (import.meta.env.PROD ? 2 : 0)
}
