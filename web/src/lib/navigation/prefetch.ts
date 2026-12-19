import type { QueryClient } from '@tanstack/react-query'
import {
  assetListOptions,
  projectListOptions,
  projectScanCountsOptions,
  scanListOptions,
  scanStatusCountsOptions,
} from '@/lib/query/query-options'

/**
 * Navigation intent prefetching.
 *
 * Only high-frequency list screens are prefetched, and only their first page
 * plus cheap aggregates. Logs, graphs, exports and every write flow are
 * deliberately excluded. Requests are throttled to {@link MAX_CONCURRENT}
 * parallel queries and failures are swallowed — prefetching must never block
 * or break navigation.
 */

export type PrefetchTarget =
  | 'projects'
  | 'project-scan-counts'
  | 'scans'
  | 'scan-status-counts'
  | 'assets'

const MAX_CONCURRENT = 2
let active = 0
const queue: Array<() => void> = []

function runLimited(task: () => Promise<unknown>): Promise<void> {
  return new Promise((resolve) => {
    const start = () => {
      active += 1
      Promise.resolve()
        .then(task)
        .catch(() => undefined)
        .finally(() => {
          active -= 1
          const next = queue.shift()
          if (next) next()
          resolve()
        })
    }

    if (active < MAX_CONCURRENT) start()
    else queue.push(start)
  })
}

/** Pure mapping used by both the prefetch scheduler and its tests. */
export function prefetchTargetsForPath(pathname: string): PrefetchTarget[] {
  switch (pathname) {
    case '/projects':
      return ['projects', 'project-scan-counts']
    case '/scans':
      return ['scans', 'scan-status-counts', 'projects']
    case '/assets':
      return ['assets', 'projects']
    default:
      return []
  }
}

function prefetchTarget(
  queryClient: QueryClient,
  target: PrefetchTarget
): Promise<unknown> {
  switch (target) {
    case 'projects':
      return queryClient.prefetchQuery(projectListOptions())
    case 'project-scan-counts':
      return queryClient.prefetchQuery(projectScanCountsOptions())
    case 'scans':
      return queryClient.prefetchQuery(scanListOptions())
    case 'scan-status-counts':
      return queryClient.prefetchQuery(scanStatusCountsOptions())
    case 'assets':
      return queryClient.prefetchQuery(assetListOptions())
  }
}

/**
 * Prefetch the data a navigation target needs. Resolves when every request
 * settled (successfully or not); callers should not await it on the render
 * path.
 */
export function prefetchPage(
  queryClient: QueryClient,
  pathname: string
): Promise<void> {
  const targets = prefetchTargetsForPath(pathname)
  if (!targets.length) return Promise.resolve()

  return Promise.all(
    targets.map((target) =>
      runLimited(() => prefetchTarget(queryClient, target))
    )
  ).then(() => undefined)
}

export interface DebouncedPrefetch {
  /** Fire after `delay` ms of sustained intent (hover/focus). */
  trigger: () => void
  /** Cancel a pending prefetch (pointer left / blur). */
  cancel: () => void
}

/**
 * Debounce a prefetch so quick pointer passes over the sidebar do not issue
 * requests. 120ms matches the navigation intent preload window.
 */
export function createDebouncedPrefetch(
  task: () => void,
  delay = 120
): DebouncedPrefetch {
  let timer: ReturnType<typeof setTimeout> | null = null

  const cancel = () => {
    if (timer === null) return
    clearTimeout(timer)
    timer = null
  }

  return {
    trigger: () => {
      cancel()
      timer = setTimeout(() => {
        timer = null
        task()
      }, delay)
    },
    cancel,
  }
}
