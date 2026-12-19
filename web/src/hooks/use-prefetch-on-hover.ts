import { useEffect, useMemo } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import {
  createDebouncedPrefetch,
  prefetchPage,
} from '@/lib/navigation/prefetch'

/**
 * Hover/focus prefetch handlers for one navigation target.
 *
 * Wire onto sidebar links (owned by the layout agent):
 *
 * ```tsx
 * const prefetch = usePrefetchOnHover(item.url)
 * <Link {...prefetch} to={item.url}>…</Link>
 * ```
 *
 * The request fires after 120ms of sustained intent and never blocks
 * navigation; failures are ignored by the prefetch layer.
 */
export function usePrefetchOnHover(pathname: string, delay = 120) {
  const queryClient = useQueryClient()

  const debounced = useMemo(
    () =>
      createDebouncedPrefetch(() => {
        void prefetchPage(queryClient, pathname)
      }, delay),
    [queryClient, pathname, delay]
  )

  useEffect(() => () => debounced.cancel(), [debounced])

  return {
    onMouseEnter: debounced.trigger,
    onFocus: debounced.trigger,
    onMouseLeave: debounced.cancel,
    onBlur: debounced.cancel,
  }
}
