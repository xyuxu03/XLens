import { AxiosError } from 'axios'
import { QueryCache, QueryClient } from '@tanstack/react-query'
import { isRequestCanceled } from '@/api/errors'
import { handleServerError } from '@/lib/handle-server-error'
import { MINUTE, SECOND } from './query-policy'
import { shouldRetryQuery } from './query-retry'

export interface QueryClientHooks {
  /**
   * Called when the session is definitively gone (401 after the refresh
   * attempt). The app owns toast + redirect; the query layer only reports it.
   */
  onUnauthorized?: () => void
}

function isUnauthorized(error: unknown): boolean {
  return error instanceof AxiosError && error.response?.status === 401
}

/**
 * Build the app-wide query client from the shared default options.
 *
 * Defaults: retry via {@link shouldRetryQuery}, focus refetch only in
 * production, 10s stale window, and no polling while the tab is hidden or
 * the window unfocused. Feature policies in `query-policy.ts` override the
 * stale/gc tiers per resource.
 */
export function createQueryClient(hooks: QueryClientHooks = {}): QueryClient {
  const notifyUnauthorized = () => hooks.onUnauthorized?.()

  return new QueryClient({
    defaultOptions: {
      queries: {
        retry: shouldRetryQuery,
        refetchOnWindowFocus: import.meta.env.PROD,
        refetchIntervalInBackground: false,
        staleTime: 10 * SECOND,
        gcTime: 5 * MINUTE,
      },
      mutations: {
        onError: (error) => {
          // Aborted requests are expected (navigation/unmount) — no toast.
          if (isRequestCanceled(error)) return
          if (isUnauthorized(error)) {
            notifyUnauthorized()
            return
          }
          handleServerError(error)
        },
      },
    },
    queryCache: new QueryCache({
      onError: (error) => {
        if (isRequestCanceled(error)) return
        if (isUnauthorized(error)) notifyUnauthorized()
      },
    }),
  })
}
