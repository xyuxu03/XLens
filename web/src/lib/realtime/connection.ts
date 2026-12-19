import { connectSse, StreamHttpError } from '@/api/stream'

export type RealtimeState =
  | 'disabled'
  | 'connecting'
  | 'live'
  | 'reconnecting'
  | 'polling'
  | 'offline'
  | 'hidden'
  | 'stale'
  | 'forbidden'
  | 'unsupported'
  | 'settled'

export interface RealtimeMeta {
  lastSyncedAt: number | null
  lastEventId: string | null
  attempts: number
  error?: string
}

export interface RealtimeEvent {
  event: string
  id?: string
  data: unknown
}

export interface RealtimeClientOptions {
  url: string | (() => string)
  enabled?: boolean
  onEvent: (event: RealtimeEvent) => void
  onStateChange?: (state: RealtimeState, meta: RealtimeMeta) => void
  /** Called after a reset/repair is requested (e.g. malformed frame). */
  onReset?: (reason?: string, event?: RealtimeEvent) => void
  /** Called once when the connection falls back to polling. */
  onFallbackPoll?: () => void
  /** Called when returning from hidden/offline so the caller calibrates once. */
  onResume?: () => void
  /** Called when a 403/404(removed)/auth failure permanently stops retries. */
  onForbidden?: (reason: string) => void
  /** Called for non-fatal parse/malformed frames. */
  onMalformed?: (reason: string) => void
  /** Maximum age without wire activity before falling back to polling. */
  heartbeatTimeoutMs?: number
  /** Retry delays after consecutive failures; the last value repeats. */
  backoffMs?: number[]
  /** Jitter fraction (0..1) applied to reconnect delays. */
  jitter?: number
  /** Polling probe interval while in fallback mode. */
  pollProbeMs?: number
  /** Disable reconnect after 404 (scan deleted or old backend). */
  stopOnNotFound?: boolean
  fetchImpl?: typeof connectSse
}

const DEFAULT_BACKOFF = [1000, 2000, 4000, 8000, 16000, 30000]
const DEFAULT_POLL_PROBE = 60_000
const DEFAULT_HEARTBEAT_TIMEOUT = 45_000

function isAbortError(error: unknown): boolean {
  if (!error) return false
  const name = (error as { name?: string }).name
  return (
    name === 'AbortError' ||
    name === 'CanceledError' ||
    (error as { code?: string }).code === 'ERR_CANCELED'
  )
}

/**
 * One browser-managed SSE subscription with explicit reconnect/backoff,
 * heartbeat watchdog, polling fallback and terminal stop semantics.
 *
 * It never uses EventSource (custom Authorization headers and Last-Event-ID
 * control require fetch); no token ever appears in the URL.
 */
export class RealtimeClient {
  private opts: RealtimeClientOptions
  private state: RealtimeState = 'disabled'
  private meta: RealtimeMeta = {
    lastSyncedAt: null,
    lastEventId: null,
    attempts: 0,
  }
  private running = false
  private connecting = false
  private hidden = false
  private offline = false
  private controller: AbortController | null = null
  private reconnectTimer: ReturnType<typeof setTimeout> | null = null
  private probeTimer: ReturnType<typeof setInterval> | null = null
  private watchdog: ReturnType<typeof setInterval> | null = null
  private lastActivityAt = 0
  private probing = false
  private generation = 0

  constructor(options: RealtimeClientOptions) {
    this.opts = options
  }

  getState(): RealtimeState {
    return this.state
  }

  getMeta(): RealtimeMeta {
    return { ...this.meta }
  }

  start() {
    if (this.running) return
    this.running = true
    if (this.hidden) {
      this.setState('hidden')
      return
    }
    if (this.offline) {
      this.setState('offline')
      return
    }
    void this.connect()
  }

  stop() {
    this.running = false
    this.generation += 1
    this.clearTimers()
    this.watchdog = null
    this.abort()
    if (
      this.state !== 'forbidden' &&
      this.state !== 'unsupported' &&
      this.state !== 'settled'
    ) {
      this.setState('disabled')
    }
  }

  /** Terminal state reached and final calibration finished: stop retrying. */
  settle() {
    this.running = false
    this.generation += 1
    this.clearTimers()
    this.abort()
    this.setState('settled')
  }

  /**
   * Reopen a settled/stopped subscription after the task re-enters an active
   * state (for example retry of a failed scan). The old notification cursor
   * is discarded so replayed terminal frames cannot immediately re-settle it.
   */
  restart() {
    if (this.state === 'forbidden' || this.state === 'unsupported') return
    this.running = true
    this.generation += 1
    this.clearTimers()
    this.abort()
    this.meta = {
      ...this.meta,
      attempts: 0,
      lastEventId: null,
      error: undefined,
    }
    if (this.hidden) {
      this.setState('hidden')
      return
    }
    if (this.offline) {
      this.setState('offline')
      return
    }
    this.setState('connecting')
    void this.connect(true)
  }

  /** Notify the client of page visibility. Closing is handled by the hook's grace delay. */
  setHidden(hidden: boolean) {
    if (this.hidden === hidden) return
    this.hidden = hidden
    if (!this.running) return
    if (hidden) {
      this.clearTimers()
      this.abort()
      this.setState('hidden')
      return
    }
    if (this.offline) {
      this.setState('offline')
      return
    }
    this.opts.onResume?.()
    void this.connect(true)
  }

  setOnline(online: boolean) {
    if (this.offline === !online) return
    this.offline = !online
    if (!this.running) return
    if (!online) {
      this.clearTimers()
      this.abort()
      this.setState('offline')
      return
    }
    if (this.hidden) {
      this.setState('hidden')
      return
    }
    this.opts.onResume?.()
    void this.connect(true)
  }

  /** Update the last-sync timestamp after the caller finishes applying an event or calibration. */
  markSynced() {
    this.meta = { ...this.meta, lastSyncedAt: Date.now() }
    this.setState(this.state)
  }

  /** Manual retry from the UI: bypass backoff and reconnect now. */
  retryNow() {
    if (!this.running) return
    if (this.hidden || this.offline) return
    this.clearTimers()
    this.abort()
    this.meta = { ...this.meta, attempts: 0 }
    void this.connect(true)
  }

  private setState(state: RealtimeState, error?: string) {
    this.state = state
    if (error !== undefined) this.meta = { ...this.meta, error }
    this.opts.onStateChange?.(state, this.getMeta())
  }

  private clearTimers() {
    if (this.reconnectTimer !== null) {
      clearTimeout(this.reconnectTimer)
      this.reconnectTimer = null
    }
    if (this.probeTimer !== null) {
      clearInterval(this.probeTimer)
      this.probeTimer = null
    }
    if (this.watchdog !== null) {
      clearInterval(this.watchdog)
      this.watchdog = null
    }
  }

  private abort() {
    this.controller?.abort()
    this.controller = null
    this.connecting = false
  }

  private url(): string {
    return typeof this.opts.url === 'function' ? this.opts.url() : this.opts.url
  }

  private async connect(force = false, probe = false) {
    if (!this.running || this.hidden || this.offline) return
    if (this.connecting && !force) return
    if (force) this.abort()
    if (this.connecting) return

    const generation = ++this.generation
    this.connecting = true
    this.probing = probe
    const controller = new AbortController()
    this.controller = controller
    this.lastActivityAt = Date.now()

    if (!probe && this.state !== 'polling' && this.state !== 'stale') {
      this.setState(this.meta.attempts > 0 ? 'reconnecting' : 'connecting')
    }
    if (!probe) this.startWatchdog(generation)

    const fetchImpl = this.opts.fetchImpl ?? connectSse
    try {
      await fetchImpl(this.url(), {
        signal: controller.signal,
        lastEventId: this.meta.lastEventId,
        callbacks: {
          onOpen: () => {
            if (generation !== this.generation) return
            this.lastActivityAt = Date.now()
          },
          onActivity: () => {
            if (generation !== this.generation) return
            this.lastActivityAt = Date.now()
          },
          onEvent: (frame) => {
            if (generation !== this.generation) return
            this.lastActivityAt = Date.now()
            this.handleFrame(frame)
          },
          onMalformed: (reason, raw) => {
            if (generation !== this.generation) return
            this.lastActivityAt = Date.now()
            this.opts.onMalformed?.(raw ? `${reason}: ${raw}` : reason)
            // A damaged frame enters calibration, never an infinite tight retry.
            this.opts.onReset?.(reason)
          },
        },
      })
      if (generation !== this.generation) return
      if (probe) return
      // Clean EOF without abort: treat as a disconnect unless terminal stopped us.
      this.handleDisconnect(generation, 'stream ended')
    } catch (error) {
      if (generation !== this.generation) return
      if (isAbortError(error) || controller.signal.aborted) return
      if (probe) {
        if (
          error instanceof StreamHttpError &&
          (error.status === 401 ||
            error.status === 403 ||
            (error.status === 404 && this.opts.stopOnNotFound !== false))
        ) {
          this.handleError(generation, error)
        }
        return
      }
      this.handleError(generation, error)
    } finally {
      if (generation === this.generation) {
        this.connecting = false
        this.probing = false
        if (this.controller === controller) this.controller = null
      }
    }
  }

  private handleFrame(frame: RealtimeEvent) {
    const wasPolling = this.state === 'polling'
    // Attach the notification cursor only after the app has handled the event
    // so a crash mid-handler cannot skip it on reconnect.
    try {
      this.opts.onEvent(frame)
    } finally {
      if (frame.id) {
        this.meta = { ...this.meta, lastEventId: frame.id }
      }
    }

    if (frame.event === 'ready') {
      this.meta = { ...this.meta, attempts: 0, error: undefined }
      this.clearProbe()
      this.setState('live')
      if (wasPolling) this.opts.onResume?.()
      return
    }

    if (frame.event === 'reset') {
      this.meta = { ...this.meta, lastEventId: null }
      this.setState('stale')
      const data = (frame.data ?? {}) as { reason?: unknown }
      const reason = typeof data.reason === 'string' ? data.reason : undefined
      this.opts.onReset?.(reason, frame)
      return
    }

    if (frame.event === 'draining') {
      // Server will close soon; let EOF drive reconnect with backoff.
      this.meta = { ...this.meta, attempts: Math.max(this.meta.attempts, 1) }
      return
    }

    if (frame.event === 'forbidden') {
      this.stopForGood('forbidden', 'forbidden')
      return
    }

    if (frame.event === 'access_revoked') {
      // The server re-validates tokens during heartbeats. Reconnecting once
      // lets authFetch refresh an expired access token; a real permission
      // revocation then fails with 401/403 and stops retries for good.
      this.meta = { ...this.meta, error: 'access_revoked' }
      this.abort()
      this.scheduleReconnect('access_revoked')
      return
    }

    if (frame.event === 'removed') {
      this.stopForGood('unsupported', 'removed')
      return
    }

    // Any valid business frame proves the stream is working.
    if (
      frame.event === 'snapshot' ||
      frame.event === 'changed' ||
      frame.event === 'log' ||
      frame.event === 'scope_changed' ||
      frame.event === 'terminal'
    ) {
      this.meta = {
        ...this.meta,
        attempts: 0,
        error: undefined,
        lastSyncedAt: Date.now(),
      }
      this.clearProbe()
      if (this.state !== 'live') this.setState('live')
      else this.opts.onStateChange?.(this.state, this.getMeta())
    }
  }

  private stopForGood(state: RealtimeState, error: string) {
    this.generation += 1
    this.running = false
    this.clearTimers()
    this.abort()
    this.meta = { ...this.meta, error }
    this.setState(state, error)
    this.opts.onForbidden?.(error)
  }

  private handleDisconnect(generation: number, reason: string) {
    if (generation !== this.generation) return
    if (!this.running || this.hidden || this.offline) return
    this.scheduleReconnect(reason)
  }

  private handleError(generation: number, error: unknown) {
    if (generation !== this.generation) return
    if (!this.running || this.hidden || this.offline) return

    if (error instanceof StreamHttpError) {
      if (error.status === 401 || error.status === 403) {
        if (error.status === 401) this.stopForGood('forbidden', 'unauthorized')
        else this.stopForGood('forbidden', 'forbidden')
        return
      }
      if (error.status === 404 && this.opts.stopOnNotFound !== false) {
        this.stopForGood('unsupported', 'not_found')
        return
      }
      if (error.status === 429) {
        const wait = error.retryAfterMs ?? 30_000
        this.scheduleReconnect('rate_limited', wait, false)
        return
      }
      this.scheduleReconnect(`http_${error.status}`)
      return
    }
    if (isAbortError(error)) return
    this.scheduleReconnect(
      error instanceof Error ? error.message : 'connection_failed'
    )
  }

  private scheduleReconnect(
    error: string,
    fixedDelayMs?: number,
    countFailure = true
  ) {
    if (!this.running || this.hidden || this.offline) return
    if (this.reconnectTimer !== null) return
    this.connecting = false
    this.controller = null

    if (countFailure) {
      const attempts = this.meta.attempts + 1
      this.meta = { ...this.meta, attempts, error }
      if (attempts >= 3) {
        this.enterPolling(error)
        return
      }
    } else {
      this.meta = { ...this.meta, error }
    }

    const wasPolling = this.state === 'polling'
    if (!wasPolling) {
      this.setState(this.meta.attempts > 0 ? 'reconnecting' : 'polling', error)
    } else {
      this.opts.onStateChange?.(this.state, this.getMeta())
    }
    const base = fixedDelayMs ?? this.backoffFor(this.meta.attempts)
    const jitterFactor = this.opts.jitter ?? 0.2
    const delay =
      jitterFactor > 0
        ? base * (1 + (Math.random() * 2 - 1) * jitterFactor)
        : base
    const generation = this.generation
    this.reconnectTimer = setTimeout(
      () => {
        this.reconnectTimer = null
        if (generation !== this.generation) return
        if (!this.running || this.hidden || this.offline) return
        if (this.state === 'polling') this.probe()
        else void this.connect()
      },
      Math.max(0, delay)
    )
  }

  private backoffFor(attempt: number): number {
    const table = this.opts.backoffMs ?? DEFAULT_BACKOFF
    const index = Math.max(0, Math.min(attempt - 1, table.length - 1))
    return table[index] ?? 30_000
  }

  private enterPolling(error: string) {
    this.clearTimers()
    this.abort()
    this.meta = { ...this.meta, error }
    this.setState('polling', error)
    this.opts.onFallbackPoll?.()
    const probeEvery = this.opts.pollProbeMs ?? DEFAULT_POLL_PROBE
    const generation = this.generation
    this.probeTimer = setInterval(() => {
      if (generation !== this.generation) return
      if (!this.running || this.hidden || this.offline) return
      this.probe()
    }, probeEvery)
  }

  /** Try the stream once while in polling fallback; stay silent on failure. */
  private probe() {
    if (this.probing || this.connecting) return
    if (!this.running || this.hidden || this.offline) return
    void this.connect(true, true)
  }

  private clearProbe() {
    if (this.probeTimer !== null) {
      clearInterval(this.probeTimer)
      this.probeTimer = null
    }
  }

  private startWatchdog(generation: number) {
    if (this.watchdog !== null) clearInterval(this.watchdog)
    this.watchdog = null
    if (this.state === 'polling') return
    const limit = this.opts.heartbeatTimeoutMs ?? DEFAULT_HEARTBEAT_TIMEOUT
    this.watchdog = setInterval(
      () => {
        if (generation !== this.generation) return
        if (!this.running || this.hidden || this.offline) return
        if (this.state === 'polling') return
        if (Date.now() - this.lastActivityAt > limit) {
          // A proxy that buffers the stream or a silently dead TCP connection
          // surfaces here: tear it down and fall back to polling.
          this.meta = {
            ...this.meta,
            attempts: Math.max(this.meta.attempts, 3),
          }
          this.enterPolling('heartbeat_timeout')
        }
      },
      Math.min(5_000, Math.max(1_000, Math.floor(limit / 3)))
    )
  }
}
