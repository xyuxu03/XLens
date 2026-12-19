import type { QueryClient } from '@tanstack/react-query'
import { queryKeys } from '@/api'

/**
 * Invalidation helpers shared by page mutations.
 *
 * Keeping them here means a project write refreshes both the project list and
 * the aggregated scan counters, and a scan write refreshes the list, detail
 * and the project-scoped totals — without each screen re-deriving the keys.
 */

/** Project create/update/delete: list + aggregated scan counts + status tabs. */
export function invalidateAfterProjectMutation(queryClient: QueryClient) {
  return Promise.all([
    queryClient.invalidateQueries({ queryKey: queryKeys.projects.all }),
    // Deleting a project cascades scans, so the status tab counts change too.
    queryClient.invalidateQueries({ queryKey: queryKeys.scans.statusCounts() }),
  ])
}

/** Scan create/lifecycle/delete: lists, details, status tabs and project totals. */
export function invalidateAfterScanMutation(queryClient: QueryClient) {
  return Promise.all([
    queryClient.invalidateQueries({ queryKey: queryKeys.scans.all }),
    // Project rows show a scan count, which is a separate aggregate endpoint.
    queryClient.invalidateQueries({
      queryKey: queryKeys.projects.scanCounts(),
    }),
  ])
}

/**
 * Drop every cached response for the current account. Called on logout,
 * 401/refresh failure and account switch so no user-scoped data leaks into
 * the next session.
 */
export function clearUserScopedCache(queryClient: QueryClient) {
  queryClient.clear()
}
