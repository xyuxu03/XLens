import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useAuthStore } from '@/stores/auth-store'
import {
  RealtimeClient,
  type RealtimeClientOptions,
  type RealtimeEvent,
  type RealtimeMeta,
  type RealtimeState,
} from '@/lib/realtime/connection'

export interface UseRealtimeStreamOptions extends Pick<
  RealtimeClientOptions,
  | 'onReset'
  | 'onFallbackPoll'
  | 'onResume'
  | 'onForbidden'
  | 'onMalformed'
  | 'heartbeatTimeoutMs'
  | 'backoffMs'
  | 'jitter'
  | 'pollProbeMs'
  | 'stopOnNotFound'
  | 'fetchImpl'
> {
  url: string | null
  enabled?: boolean
  /** Delay before closing the stream when the tab becomes hidden. */
  hiddenGraceMs?: number
  onEvent: (event: RealtimeEvent) => void
}

export interface RealtimeView {
  state: RealtimeState
  lastSyncedAt: number | null
  lastEventId: string | null
  attempts: number
  error?: string
  isLive: boolean
  retry: () => void
  restart: () => void
  markSynced: () => void
  settle: () => void
}

/**
 * React binding for a realtime SSE stream.
 *
 * Owns visibility grace-close (15s), online/offline changes, Strict Mode
 * cleanup, and account/session isolation. Every callback is held in a ref so
 * changing render closures never reconnect the stream.
 */
export function useRealtimeStream(
  options: UseRealtimeStreamOptions
): RealtimeView {
  const { url, enabled = true, hiddenGraceMs = 15_000, ...rest } = options
  const userKey = useAuthStore((s) => s.auth.user?.id ?? null)
  const userRole = useAuthStore((s) => s.auth.user?.role ?? '')
  const hasToken = useAuthStore((s) => Boolean(s.auth.accessToken))

  const callbacksRef = useRef(rest)
  const onEventRef = useRef(options.onEvent)
  useEffect(() => {
    callbacksRef.current = rest
    onEventRef.current = options.onEvent
  })

  const clientRef = useRef<RealtimeClient | null>(null)
  const [state, setState] = useState<RealtimeState>(
    enabled && url && hasToken && userKey ? 'connecting' : 'disabled'
  )
  const [meta, setMeta] = useState<RealtimeMeta>({
    lastSyncedAt: null,
    lastEventId: null,
    attempts: 0,
  })
  const [visible, setVisible] = useState(
    typeof document === 'undefined'
      ? true
      : document.visibilityState === 'visible'
  )

  const active = Boolean(enabled && url && hasToken && userKey)

  useEffect(() => {
    if (!active || !url) return

    let hiddenTimer: ReturnType<typeof setTimeout> | null = null
    let closedForHidden = false

    const client = new RealtimeClient({
      url,
      onStateChange: (next, nextMeta) => {
        if (clientRef.current !== client) return
        setState(next)
        setMeta(nextMeta)
      },
      onEvent: (event) => {
        if (clientRef.current !== client) return
        onEventRef.current(event)
      },
      onReset: (reason, event) => {
        if (clientRef.current !== client) return
        callbacksRef.current.onReset?.(reason, event)
      },
      onFallbackPoll: () => {
        if (clientRef.current !== client) return
        callbacksRef.current.onFallbackPoll?.()
      },
      onResume: () => {
        if (clientRef.current !== client) return
        callbacksRef.current.onResume?.()
      },
      onForbidden: (reason) => {
        if (clientRef.current !== client) return
        callbacksRef.current.onForbidden?.(reason)
      },
      onMalformed: (reason) => {
        if (clientRef.current !== client) return
        callbacksRef.current.onMalformed?.(reason)
      },
      heartbeatTimeoutMs: callbacksRef.current.heartbeatTimeoutMs,
      backoffMs: callbacksRef.current.backoffMs,
      jitter: callbacksRef.current.jitter,
      pollProbeMs: callbacksRef.current.pollProbeMs,
      stopOnNotFound: callbacksRef.current.stopOnNotFound,
      fetchImpl: callbacksRef.current.fetchImpl,
    })
    clientRef.current = client

    const initialHidden =
      typeof document !== 'undefined' && document.visibilityState === 'hidden'
    if (initialHidden) {
      client.setHidden(true)
      closedForHidden = true
    } else if (typeof navigator !== 'undefined' && navigator.onLine === false) {
      client.setOnline(false)
    }
    client.start()

    const onVisibility = () => {
      const hidden = document.visibilityState === 'hidden'
      setVisible(!hidden)
      if (hidden) {
        if (hiddenTimer !== null) return
        hiddenTimer = setTimeout(() => {
          hiddenTimer = null
          if (clientRef.current !== client) return
          closedForHidden = true
          client.setHidden(true)
        }, hiddenGraceMs)
        return
      }
      if (hiddenTimer !== null) {
        clearTimeout(hiddenTimer)
        hiddenTimer = null
      }
      if (closedForHidden) {
        closedForHidden = false
        client.setHidden(false)
      } else {
        // Stream stayed open; still calibrate once on return.
        callbacksRef.current.onResume?.()
      }
    }
    const onOnline = () => client.setOnline(true)
    const onOffline = () => client.setOnline(false)

    document.addEventListener('visibilitychange', onVisibility)
    window.addEventListener('online', onOnline)
    window.addEventListener('offline', onOffline)

    return () => {
      if (hiddenTimer !== null) clearTimeout(hiddenTimer)
      document.removeEventListener('visibilitychange', onVisibility)
      window.removeEventListener('online', onOnline)
      window.removeEventListener('offline', onOffline)
      if (clientRef.current === client) clientRef.current = null
      client.stop()
    }
  }, [active, url, userKey, userRole, hasToken, hiddenGraceMs])

  const retry = useCallback(() => {
    clientRef.current?.retryNow()
  }, [])

  const markSynced = useCallback(() => {
    clientRef.current?.markSynced()
  }, [])

  const settle = useCallback(() => {
    clientRef.current?.settle()
  }, [])

  const restart = useCallback(() => {
    clientRef.current?.restart()
  }, [])

  const displayState: RealtimeState = !active
    ? 'disabled'
    : !visible && state === 'live'
      ? 'hidden'
      : state

  return useMemo(
    () => ({
      state: displayState,
      lastSyncedAt: meta.lastSyncedAt,
      lastEventId: meta.lastEventId,
      attempts: meta.attempts,
      error: meta.error,
      isLive: active && state === 'live',
      retry,
      restart,
      markSynced,
      settle,
    }),
    [active, displayState, state, meta, retry, restart, markSynced, settle]
  )
}
