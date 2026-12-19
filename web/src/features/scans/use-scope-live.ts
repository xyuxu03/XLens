import { useCallback, useEffect, useMemo, useRef } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { queryKeys } from '@/api'
import { apiUrl } from '@/api/base-url'
import { useConsoleCapabilities } from '@/hooks/use-console-capabilities'
import { useRealtimeStream } from '@/hooks/use-realtime-stream'

export interface UseScopeLiveOptions {
  /** Empty = the whole visible project scope (existing access policy). */
  projectId?: string
  /** When false the subscription is closed (e.g. auto-refresh switch off). */
  enabled?: boolean
}

/**
 * Scope-level realtime stream for list/dashboard/project screens.
 *
 * There is at most one stream per mounted business view (the current route);
 * it never opens per table row. Incoming `scope_changed` notifications and
 * reconnect calibrations are coalesced so bursts of task updates refresh the
 * list/counts/dashboard once while preserving selection and pagination state.
 */
export function useScopeLive(options: UseScopeLiveOptions = {}) {
  const { projectId, enabled = true } = options
  const queryClient = useQueryClient()
  const capabilities = useConsoleCapabilities()
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null)
  const pendingRef = useRef(new Set<string>())
  const handshakePendingRef = useRef(true)

  useEffect(() => {
    handshakePendingRef.current = true
  }, [projectId])

  useEffect(
    () => () => {
      if (timerRef.current !== null) clearTimeout(timerRef.current)
    },
    []
  )

  const flush = useCallback(() => {
    if (timerRef.current !== null) return
    timerRef.current = setTimeout(() => {
      timerRef.current = null
      const pending = pendingRef.current
      pendingRef.current = new Set()
      if (!pending.size) return
      const tasks: Array<Promise<unknown>> = []
      if (pending.has('scans')) {
        tasks.push(
          queryClient.invalidateQueries({ queryKey: queryKeys.scans.all })
        )
      }
      if (pending.has('statusCounts')) {
        tasks.push(
          queryClient.invalidateQueries({
            queryKey: queryKeys.scans.statusCounts(),
          })
        )
      }
      if (pending.has('scanCounts')) {
        tasks.push(
          queryClient.invalidateQueries({
            queryKey: queryKeys.projects.scanCounts(),
          })
        )
      }
      if (pending.has('projects')) {
        tasks.push(
          queryClient.invalidateQueries({ queryKey: queryKeys.projects.all })
        )
      }
      if (pending.has('dashboard')) {
        tasks.push(
          queryClient.invalidateQueries({ queryKey: queryKeys.dashboard.all })
        )
      }
      if (pending.has('recentEvents')) {
        tasks.push(
          queryClient.invalidateQueries({ queryKey: queryKeys.dashboard.all })
        )
      }
      if (tasks.length) void Promise.allSettled(tasks)
    }, 250)
  }, [queryClient])

  const scheduleCalibrate = useCallback(() => {
    pendingRef.current.add('scans')
    pendingRef.current.add('statusCounts')
    pendingRef.current.add('scanCounts')
    pendingRef.current.add('projects')
    pendingRef.current.add('dashboard')
    flush()
  }, [flush])

  const handleEvent = useCallback(
    (frame: { event: string; data: unknown }) => {
      const data = (frame.data ?? {}) as Record<string, unknown>
      switch (frame.event) {
        case 'ready': {
          // First connection: initial list/count queries are already in
          // flight/fresh; the handshake snapshot follows immediately.
          if (handshakePendingRef.current) return
          scheduleCalibrate()
          return
        }
        case 'reset': {
          // onReset(reason) owns reset calibration.
          return
        }
        case 'removed': {
          handshakePendingRef.current = false
          pendingRef.current.add('projects')
          pendingRef.current.add('scans')
          pendingRef.current.add('statusCounts')
          pendingRef.current.add('scanCounts')
          pendingRef.current.add('dashboard')
          flush()
          return
        }
        case 'scope_changed': {
          const changes = Array.isArray(data.changes)
            ? (data.changes as string[])
            : Array.isArray(data.resources)
              ? (data.resources as string[])
              : []
          const wasHandshake = handshakePendingRef.current
          handshakePendingRef.current = false
          // The server handshake scope snapshot carries no actual change;
          // initial queries are fresh and reconnect `ready` calibrates.
          if (
            wasHandshake &&
            changes.length === 1 &&
            changes[0] === 'snapshot'
          ) {
            return
          }
          const add = (key: string) => pendingRef.current.add(key)
          add('scans')
          add('statusCounts')
          add('scanCounts')
          add('dashboard')
          add('recentEvents')
          if (!changes.length || changes.some((c) => c.includes('project'))) {
            add('projects')
          }
          flush()
          return
        }
        default:
          return
      }
    },
    [flush, scheduleCalibrate]
  )

  const handleReset = useCallback(
    (reason?: string) => {
      if (handshakePendingRef.current && reason === 'no_cursor') return
      scheduleCalibrate()
    },
    [scheduleCalibrate]
  )

  const active = enabled && capabilities.ready && capabilities.scopeStream
  const live = useRealtimeStream({
    url: active
      ? apiUrl('/events/stream', {
          project_id: projectId || undefined,
        })
      : null,
    enabled: active,
    onEvent: handleEvent,
    onReset: handleReset,
    onResume: scheduleCalibrate,
    onFallbackPoll: scheduleCalibrate,
  })

  const shouldPoll = useMemo(() => {
    if (capabilities.ready && !capabilities.scopeStream) return true
    if (live.state === 'forbidden' || live.state === 'unsupported') return false
    if (live.isLive) return false
    return true
  }, [capabilities.ready, capabilities.scopeStream, live.isLive, live.state])

  return {
    ...live,
    enabled: capabilities.ready && capabilities.scopeStream,
    shouldPoll,
  }
}
