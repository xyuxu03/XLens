import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { queryKeys } from '@/api'
import { apiUrl } from '@/api/base-url'
import { invalidateAfterScanMutation } from '@/lib/query/query-invalidation'
import { useConsoleCapabilities } from '@/hooks/use-console-capabilities'
import { useRealtimeStream } from '@/hooks/use-realtime-stream'
import { actionsForStatus, isTerminalStatus } from './utils'

type SnapshotPayload = {
  scan_id?: string
  status?: Api.Scan.ScanStatus
  progress?: Partial<Api.Scan.ScanProgress>
  observed_at?: string
  name?: string
  target_count?: number
  target_preview?: string[]
  allowed_actions?: string[]
  error?: string
}

type ChangedPayload = {
  scan_id?: string
  resources?: string[]
  latest_event_seq?: string | number
}

type TerminalPayload = {
  scan_id?: string
  status?: Api.Scan.ScanStatus
  latest_event_seq?: string | number
}

type ScanPatch = Pick<
  Api.Scan.Scan,
  | 'status'
  | 'progress'
  | 'name'
  | 'target_count'
  | 'target_preview'
  | 'allowed_actions'
  | 'error'
>

function matchesScan(scan: Api.Scan.Scan, scanId: string, payloadId?: string) {
  return (
    scan.id === scanId ||
    String(scan.seq) === scanId ||
    (payloadId ? scan.id === payloadId : false)
  )
}

function references(
  scanRef: string,
  canonicalRef: { current: string },
  payloadId?: string
): string[] {
  const refs = new Set<string>()
  if (scanRef) refs.add(scanRef)
  if (canonicalRef.current) refs.add(canonicalRef.current)
  if (payloadId) refs.add(payloadId)
  return [...refs]
}

function matchesRefs(scan: Api.Scan.Scan, refs: string[]) {
  return refs.some((ref) => matchesScan(scan, ref, ref))
}

/**
 * Collect every identity a scan may be cached under: the route ref (a public
 * seq such as "7"), the canonical full scan id, and any id learned from an
 * SSE payload or an already-loaded detail/list row. All cache invalidation
 * and removal must cover the full set so seq-addressed routes update the same
 * results/diff/observations/log caches as id-addressed ones.
 */
function collectScanIds(
  queryClient: ReturnType<typeof useQueryClient>,
  scanRef: string,
  canonicalRef: { current: string },
  payloadId?: string
): string[] {
  const ids = new Set(references(scanRef, canonicalRef, payloadId))
  const ingest = (scan: Api.Scan.Scan | undefined | null) => {
    if (!scan) return
    if (matchesRefs(scan, [...ids])) ids.add(scan.id)
  }
  for (const [, detail] of queryClient.getQueriesData<Api.Scan.ScanDetail>({
    queryKey: ['scans', 'detail'],
  })) {
    ingest(detail)
  }
  for (const [key, summary] of queryClient.getQueriesData<Api.Scan.ScanSummary>(
    {
      queryKey: ['scans', 'summary'],
    }
  )) {
    const keyId = typeof key[2] === 'string' ? key[2] : ''
    if (summary?.scan_id && (ids.has(keyId) || ids.has(summary.scan_id))) {
      ids.add(summary.scan_id)
    }
  }
  for (const [, page] of queryClient.getQueriesData<
    Api.Common.Paginated<Api.Scan.Scan>
  >({ queryKey: ['scans', 'list'] })) {
    if (page && Array.isArray(page.items)) {
      for (const scan of page.items) ingest(scan)
    }
  }
  for (const [, page] of queryClient.getQueriesData<Api.Scan.Scan[]>({
    queryKey: ['scans', 'list'],
  })) {
    if (Array.isArray(page)) {
      for (const scan of page) ingest(scan)
    }
  }
  return [...ids]
}

function patchScanCaches(
  queryClient: ReturnType<typeof useQueryClient>,
  scanRef: string,
  patch: Partial<ScanPatch>,
  payloadId: string | undefined,
  canonicalRef: { current: string }
): { statusChanged: boolean } {
  if (payloadId) canonicalRef.current = payloadId
  const refs = references(scanRef, canonicalRef, payloadId)
  const effectivePatch: Partial<ScanPatch> = { ...patch }
  // Older servers omitted allowed_actions from snapshots; never leave the
  // previous status's action list in place after a status transition.
  if (
    effectivePatch.status !== undefined &&
    effectivePatch.allowed_actions === undefined
  ) {
    effectivePatch.allowed_actions = actionsForStatus(effectivePatch.status)
  }
  let statusChanged = false
  const apply = (scan: Api.Scan.Scan) => ({
    ...scan,
    ...effectivePatch,
    ...(effectivePatch.progress
      ? {
          progress: {
            ...scan.progress,
            ...effectivePatch.progress,
          },
        }
      : {}),
  })

  for (const [key, previous] of queryClient.getQueriesData<Api.Scan.ScanDetail>(
    { queryKey: ['scans', 'detail'] }
  )) {
    if (!previous || !matchesRefs(previous, refs)) continue
    if (
      effectivePatch.status !== undefined &&
      previous.status !== effectivePatch.status
    ) {
      statusChanged = true
    }
    queryClient.setQueryData(key, apply(previous))
  }

  if (effectivePatch.progress) {
    for (const [
      key,
      previous,
    ] of queryClient.getQueriesData<Api.Scan.ScanSummary>({
      queryKey: ['scans', 'summary'],
    })) {
      if (!previous) continue
      const keyId = typeof key[2] === 'string' ? key[2] : ''
      if (!refs.includes(keyId) && !refs.includes(previous.scan_id)) continue
      queryClient.setQueryData(key, {
        ...previous,
        progress: {
          ...previous.progress,
          ...effectivePatch.progress,
        } as Api.Scan.ScanSummary['progress'],
      })
    }
  }

  for (const [key, previous] of queryClient.getQueriesData<
    Api.Common.Paginated<Api.Scan.Scan>
  >({ queryKey: ['scans', 'list'] })) {
    if (!previous || !Array.isArray(previous.items)) continue
    let changed = false
    const items = previous.items.map((scan) => {
      if (!matchesRefs(scan, refs)) return scan
      changed = true
      if (
        effectivePatch.status !== undefined &&
        scan.status !== effectivePatch.status
      ) {
        statusChanged = true
      }
      return apply(scan)
    })
    if (changed) queryClient.setQueryData(key, { ...previous, items })
  }

  for (const [key, previous] of queryClient.getQueriesData<Api.Scan.Scan[]>({
    queryKey: ['scans', 'list'],
  })) {
    if (!Array.isArray(previous)) continue
    let changed = false
    const items = previous.map((scan) => {
      if (!matchesRefs(scan, refs)) return scan
      changed = true
      if (
        effectivePatch.status !== undefined &&
        scan.status !== effectivePatch.status
      ) {
        statusChanged = true
      }
      return apply(scan)
    })
    if (changed) queryClient.setQueryData(key, items)
  }

  return { statusChanged }
}

function patchFromSnapshot(data: SnapshotPayload): Partial<ScanPatch> {
  const patch: Partial<ScanPatch> = {}
  if (data.status) patch.status = data.status
  if (data.progress) patch.progress = data.progress as Api.Scan.ScanProgress
  if (data.name !== undefined) patch.name = data.name
  if (data.target_count !== undefined) patch.target_count = data.target_count
  if (data.target_preview !== undefined)
    patch.target_preview = data.target_preview
  if (data.allowed_actions !== undefined)
    patch.allowed_actions = data.allowed_actions
  if (data.error !== undefined) patch.error = data.error
  return patch
}

export type TerminalSyncState = 'idle' | 'syncing' | 'done' | 'partial'

export interface UseScanLiveOptions {
  /** Current known task status (optional; enables paused display hints). */
  status?: Api.Scan.ScanStatus | null
  /** Called when the server signals the event log changed (coalesced). */
  onEventsChanged?: (latestSeq?: string) => void
}

/**
 * Page-level live subscription for one scan.
 *
 * One stream per detail page; all tabs share it. When live, the caller should
 * disable high-frequency REST polling and rely on `changed`/`terminal`
 * notifications plus a sparse consistency check. Without server capability
 * detection this hook stays disabled and the existing polling path keeps
 * working unchanged.
 *
 * The route parameter may be a public seq (`/scans/7`) or the canonical id.
 * Business caches (results, diff, observations, events) are keyed by the full
 * scan id, so invalidation resolves every alias before touching the cache.
 */
export function useScanLive(scanId: string, options: UseScanLiveOptions) {
  const { onEventsChanged } = options
  const queryClient = useQueryClient()
  const capabilities = useConsoleCapabilities()
  const [terminalSyncState, setTerminalSyncState] = useState<{
    scanId: string
    state: TerminalSyncState
  }>({ scanId, state: 'idle' })
  const [removedScanId, setRemovedScanId] = useState<string | null>(null)
  const [actionsState, setActionsState] = useState<{
    scanId: string
    unconfirmed: boolean
  }>({ scanId, unconfirmed: false })

  const eventsCallbackRef = useRef(onEventsChanged)
  useEffect(() => {
    eventsCallbackRef.current = onEventsChanged
  }, [onEventsChanged])

  const invalidateTimer = useRef<ReturnType<typeof setTimeout> | null>(null)
  const pendingInvalidations = useRef(new Set<string>())
  const terminalHandledFor = useRef<string | null>(null)
  const markSyncedRef = useRef<(() => void) | null>(null)
  const canonicalRef = useRef<string>(scanId)
  const payloadIdRef = useRef<string | undefined>(undefined)
  const handshakePendingRef = useRef(true)
  const lastStatusRef = useRef<string | null>(null)

  useEffect(() => {
    canonicalRef.current = scanId
    payloadIdRef.current = undefined
    handshakePendingRef.current = true
    lastStatusRef.current = null
  }, [scanId])

  const terminalSync =
    terminalSyncState.scanId === scanId ? terminalSyncState.state : 'idle'
  const setTerminalSync = useCallback(
    (state: TerminalSyncState) => setTerminalSyncState({ scanId, state }),
    [scanId]
  )
  const removed = removedScanId === scanId
  const actionsUnconfirmed =
    actionsState.scanId === scanId ? actionsState.unconfirmed : false
  const setActionsUnconfirmed = useCallback(
    (unconfirmed: boolean) => setActionsState({ scanId, unconfirmed }),
    [scanId]
  )

  useEffect(
    () => () => {
      if (invalidateTimer.current !== null)
        clearTimeout(invalidateTimer.current)
    },
    []
  )

  const idsNow = useCallback(
    (payloadId?: string) =>
      collectScanIds(queryClient, scanId, canonicalRef, payloadId),
    [queryClient, scanId]
  )

  const invalidateScanKeys = useCallback(
    async (ids: string[], includeWindow = true) => {
      const tasks: Array<Promise<unknown>> = []
      for (const id of ids) {
        tasks.push(
          queryClient.invalidateQueries({
            queryKey: queryKeys.scans.detail(id),
          }),
          queryClient.invalidateQueries({
            queryKey: queryKeys.scans.summary(id),
          }),
          queryClient.invalidateQueries({
            queryKey: queryKeys.scans.targets(id),
          }),
          queryClient.invalidateQueries({
            queryKey: [...queryKeys.scans.all, 'results', id],
          }),
          queryClient.invalidateQueries({
            queryKey: [...queryKeys.scans.all, 'observations', id],
          }),
          queryClient.invalidateQueries({
            queryKey: queryKeys.scans.diff(id),
          }),
          queryClient.invalidateQueries({
            queryKey: [...queryKeys.scans.all, 'diff-paged', id],
          })
        )
        if (includeWindow) {
          tasks.push(
            queryClient.invalidateQueries({
              queryKey: [...queryKeys.scans.all, 'events-window', id],
            })
          )
        }
      }
      await Promise.allSettled(tasks)
    },
    [queryClient]
  )

  const flushInvalidations = useCallback(() => {
    if (invalidateTimer.current !== null) return
    invalidateTimer.current = setTimeout(() => {
      invalidateTimer.current = null
      const resources = pendingInvalidations.current
      pendingInvalidations.current = new Set()
      const ids = idsNow(payloadIdRef.current)
      const keys: Array<Promise<unknown>> = []
      if (resources.has('stages')) {
        for (const id of ids) {
          keys.push(
            queryClient.invalidateQueries({
              queryKey: queryKeys.scans.detail(id),
            })
          )
        }
      }
      if (resources.has('summary')) {
        for (const id of ids) {
          keys.push(
            queryClient.invalidateQueries({
              queryKey: queryKeys.scans.summary(id),
            }),
            queryClient.invalidateQueries({
              queryKey: queryKeys.scans.detail(id),
            })
          )
        }
      }
      if (resources.has('targets')) {
        for (const id of ids) {
          keys.push(
            queryClient.invalidateQueries({
              queryKey: queryKeys.scans.targets(id),
            })
          )
        }
      }
      if (resources.has('results')) {
        for (const id of ids) {
          keys.push(
            queryClient.invalidateQueries({
              queryKey: [...queryKeys.scans.all, 'results', id],
            }),
            queryClient.invalidateQueries({
              queryKey: [...queryKeys.scans.all, 'observations', id],
            })
          )
        }
      }
      if (resources.has('diff')) {
        for (const id of ids) {
          keys.push(
            queryClient.invalidateQueries({
              queryKey: queryKeys.scans.diff(id),
            }),
            queryClient.invalidateQueries({
              queryKey: [...queryKeys.scans.all, 'diff-paged', id],
            })
          )
        }
      }
      if (resources.has('events')) {
        eventsCallbackRef.current?.()
        for (const id of ids) {
          keys.push(
            queryClient.invalidateQueries({
              queryKey: [...queryKeys.scans.all, 'events-window', id],
            }),
            queryClient.invalidateQueries({
              queryKey: [...queryKeys.scans.all, 'events', id],
            })
          )
        }
      }
      if (resources.has('scope')) {
        keys.push(
          queryClient.invalidateQueries({
            queryKey: queryKeys.scans.statusCounts(),
          }),
          queryClient.invalidateQueries({
            queryKey: queryKeys.projects.scanCounts(),
          })
        )
      }
      if (keys.length) void Promise.allSettled(keys)
    }, 80)
  }, [idsNow, queryClient])

  const scheduleCalibrate = useCallback(() => {
    pendingInvalidations.current.add('stages')
    pendingInvalidations.current.add('summary')
    pendingInvalidations.current.add('results')
    pendingInvalidations.current.add('diff')
    pendingInvalidations.current.add('targets')
    pendingInvalidations.current.add('events')
    flushInvalidations()
  }, [flushInvalidations])

  const runTerminalSync = useCallback(async () => {
    setTerminalSync('syncing')
    const ids = idsNow(payloadIdRef.current)
    const results = await Promise.allSettled([
      invalidateScanKeys(ids, true),
      invalidateAfterScanMutation(queryClient),
      queryClient.invalidateQueries({
        queryKey: queryKeys.scans.statusCounts(),
      }),
    ])
    const failed = results.some((result) => result.status === 'rejected')
    const idSet = new Set(ids)
    // React Query invalidateQueries resolves even when an individual refetch
    // errored; inspect mounted query errors as well.
    const states = queryClient
      .getQueryCache()
      .getAll()
      .filter((query) => {
        const key = query.queryKey
        return (
          key[0] === 'scans' && typeof key[2] === 'string' && idSet.has(key[2])
        )
      })
    const hasError = states.some((query) => query.state.status === 'error')
    if (failed || hasError) {
      setTerminalSync('partial')
      return false
    }
    setTerminalSync('done')
    return true
  }, [idsNow, invalidateScanKeys, queryClient, setTerminalSync])

  const handleEvent = useCallback(
    (frame: { event: string; id?: string; data: unknown }) => {
      const data = (frame.data ?? {}) as Record<string, unknown>
      switch (frame.event) {
        case 'ready': {
          // The first ready follows the initial page load; queries are fresh
          // and the handshake snapshot will patch the caches directly.
          if (handshakePendingRef.current) return
          scheduleCalibrate()
          return
        }
        case 'reset': {
          // Connection invokes onReset(reason) separately; keep reset
          // calibration in one place to avoid duplicate refetches.
          return
        }
        case 'snapshot': {
          const snapshot = data as SnapshotPayload
          if (snapshot.scan_id) {
            canonicalRef.current = snapshot.scan_id
            payloadIdRef.current = snapshot.scan_id
          }
          handshakePendingRef.current = false
          const patch = patchFromSnapshot(snapshot)
          const { statusChanged } = patchScanCaches(
            queryClient,
            scanId,
            patch,
            snapshot.scan_id,
            canonicalRef
          )
          if (snapshot.allowed_actions !== undefined) {
            setActionsUnconfirmed(false)
          } else if (statusChanged) {
            // The snapshot changed the status without an authoritative action
            // list (older server): mark actions unconfirmed until the detail
            // summary refetch returns the fresh permissions.
            setActionsUnconfirmed(true)
            const ids = idsNow(snapshot.scan_id)
            const tasks: Array<Promise<unknown>> = []
            for (const id of ids) {
              tasks.push(
                queryClient.invalidateQueries({
                  queryKey: queryKeys.scans.detail(id),
                }),
                queryClient.invalidateQueries({
                  queryKey: queryKeys.scans.summary(id),
                })
              )
            }
            void Promise.allSettled(tasks).then(() =>
              setActionsUnconfirmed(false)
            )
          }
          return
        }
        case 'changed': {
          const changed = data as ChangedPayload
          if (changed.scan_id) {
            canonicalRef.current = changed.scan_id
            payloadIdRef.current = changed.scan_id
          }
          if (changed.latest_event_seq !== undefined) {
            eventsCallbackRef.current?.(String(changed.latest_event_seq))
          }
          if (changed.resources?.includes('summary')) {
            // A summary refresh refreshes allowed_actions as well; if this
            // fails, the next snapshot/changed event retries.
          }
          for (const resource of changed.resources ?? []) {
            pendingInvalidations.current.add(resource)
          }
          if (changed.resources?.length) flushInvalidations()
          return
        }
        case 'terminal': {
          const terminal = data as TerminalPayload
          if (terminal.scan_id) {
            canonicalRef.current = terminal.scan_id
            payloadIdRef.current = terminal.scan_id
          }
          handshakePendingRef.current = false
          if (terminal.status) {
            patchScanCaches(
              queryClient,
              scanId,
              { status: terminal.status },
              terminal.scan_id,
              canonicalRef
            )
          }
          if (terminalHandledFor.current === scanId) return
          terminalHandledFor.current = scanId
          void runTerminalSync().then((ok) => {
            if (ok) {
              setActionsUnconfirmed(false)
              markSyncedRef.current?.()
            }
          })
          return
        }
        case 'removed': {
          setRemovedScanId(scanId)
          terminalHandledFor.current = scanId
          const ids = idsNow(
            typeof data.scan_id === 'string' ? data.scan_id : undefined
          )
          for (const id of ids) {
            queryClient.removeQueries({
              queryKey: queryKeys.scans.detail(id),
            })
            queryClient.removeQueries({
              queryKey: queryKeys.scans.summary(id),
            })
            queryClient.removeQueries({
              queryKey: queryKeys.scans.targets(id),
            })
            queryClient.removeQueries({
              queryKey: [...queryKeys.scans.all, 'results', id],
            })
            queryClient.removeQueries({
              queryKey: [...queryKeys.scans.all, 'observations', id],
            })
            queryClient.removeQueries({
              queryKey: queryKeys.scans.diff(id),
            })
            queryClient.removeQueries({
              queryKey: [...queryKeys.scans.all, 'events-window', id],
            })
          }
          void invalidateAfterScanMutation(queryClient)
          void queryClient.invalidateQueries({
            queryKey: queryKeys.scans.statusCounts(),
          })
          return
        }
        case 'scope_changed': {
          if (data.project_id) {
            void queryClient.invalidateQueries({
              queryKey: queryKeys.scans.statusCounts(),
            })
            void queryClient.invalidateQueries({
              queryKey: queryKeys.projects.scanCounts(),
            })
          }
          return
        }
        default:
          return
      }
    },
    [
      flushInvalidations,
      idsNow,
      queryClient,
      runTerminalSync,
      scanId,
      scheduleCalibrate,
      setActionsUnconfirmed,
    ]
  )

  const handleReset = useCallback(
    (reason?: string) => {
      // Handshake reset (`no_cursor`) on the first connection is followed by
      // an authoritative snapshot; the initial queries were just fetched.
      if (handshakePendingRef.current && reason === 'no_cursor') return
      scheduleCalibrate()
    },
    [scheduleCalibrate]
  )

  const handleForbidden = useCallback(
    (reason: string) => {
      if (reason === 'removed') return
      // Access expired/revoked or the task is gone: stop showing cached task
      // data immediately and mark list/count caches stale.
      const ids = idsNow()
      for (const id of ids) {
        queryClient.removeQueries({ queryKey: queryKeys.scans.detail(id) })
        queryClient.removeQueries({ queryKey: queryKeys.scans.summary(id) })
        queryClient.removeQueries({ queryKey: queryKeys.scans.targets(id) })
        queryClient.removeQueries({
          queryKey: [...queryKeys.scans.all, 'results', id],
        })
        queryClient.removeQueries({
          queryKey: [...queryKeys.scans.all, 'observations', id],
        })
        queryClient.removeQueries({ queryKey: queryKeys.scans.diff(id) })
        queryClient.removeQueries({
          queryKey: [...queryKeys.scans.all, 'events-window', id],
        })
      }
      void invalidateAfterScanMutation(queryClient)
      void queryClient.invalidateQueries({
        queryKey: queryKeys.scans.statusCounts(),
      })
    },
    [idsNow, queryClient]
  )

  const live = useRealtimeStream({
    url:
      scanId && capabilities.ready && capabilities.scanStream
        ? apiUrl(`/scans/${encodeURIComponent(scanId)}/stream`)
        : null,
    enabled: capabilities.ready && capabilities.scanStream,
    onEvent: handleEvent,
    onReset: handleReset,
    onResume: scheduleCalibrate,
    onFallbackPoll: scheduleCalibrate,
    onForbidden: handleForbidden,
    stopOnNotFound: true,
  })

  useEffect(() => {
    markSyncedRef.current = live.markSynced
  }, [live.markSynced])

  const retryTerminalSync = useCallback(() => {
    terminalHandledFor.current = scanId
    void runTerminalSync().then((ok) => {
      if (ok) markSyncedRef.current?.()
    })
  }, [runTerminalSync, scanId])

  const liveState = live.state
  const restartLive = live.restart

  // A terminal task can be retried in place (same scan id) and become active
  // again. Reset the settled lifecycle and reopen the subscription; polling
  // stays enabled while the stream is reconnecting.
  const syncStatus = useCallback(
    (next: string | null | undefined) => {
      const value = next ?? null
      const previous = lastStatusRef.current
      lastStatusRef.current = value
      if (!value) return
      if (isTerminalStatus(value)) return
      const reactivated =
        (previous !== null && isTerminalStatus(previous)) ||
        terminalHandledFor.current === scanId
      if (!reactivated) return
      terminalHandledFor.current = null
      setTerminalSyncState({ scanId, state: 'idle' })
      setActionsState({ scanId, unconfirmed: false })
      if (liveState !== 'forbidden' && liveState !== 'unsupported') {
        restartLive()
      }
    },
    [liveState, restartLive, scanId]
  )

  const shouldPoll = useMemo(() => {
    if (capabilities.ready && !capabilities.scanStream) return true
    if (live.state === 'forbidden' || live.state === 'unsupported') return false
    if (live.state === 'settled') return false
    if (live.isLive) return false
    return true
  }, [capabilities.ready, capabilities.scanStream, live.isLive, live.state])

  // Stop the stream once the terminal final sync succeeds, even if the
  // server already closed the connection and a reconnect was scheduled.
  const settleLive = live.settle
  useEffect(() => {
    if (
      terminalSync === 'done' &&
      liveState !== 'settled' &&
      liveState !== 'disabled' &&
      liveState !== 'forbidden' &&
      liveState !== 'unsupported'
    ) {
      settleLive()
    }
  }, [terminalSync, liveState, settleLive])

  const pollingAllowed =
    !removed &&
    live.state !== 'forbidden' &&
    live.state !== 'unsupported' &&
    live.state !== 'settled'

  return {
    ...live,
    enabled: capabilities.ready && capabilities.scanStream,
    capabilities,
    shouldPoll,
    pollingAllowed,
    terminalSync,
    retryTerminalSync,
    removed,
    forbidden: live.state === 'forbidden',
    actionsUnconfirmed,
    syncStatus,
  }
}
