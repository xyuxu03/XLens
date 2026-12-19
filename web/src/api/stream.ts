import { readSseBody, type SseFrame } from '@/lib/realtime/sse-parser'
import { authFetch } from './auth-fetch'

/**
 * Error raised for a failed SSE connection after HTTP status handling.
 * `retryAfterMs` carries the server's Retry-After hint (for 429/503).
 */
export class StreamHttpError extends Error {
  status: number
  retryAfterMs?: number

  constructor(message: string, status: number, retryAfterMs?: number) {
    super(message)
    this.name = 'StreamHttpError'
    this.status = status
    this.retryAfterMs = retryAfterMs
  }
}

export interface StreamCallbacks {
  /** Called once the response is accepted as an event stream. */
  onOpen?: (response: Response) => void
  /** Called for each valid parsed business frame with JSON-decoded data. */
  onEvent: (frame: { event: string; id?: string; data: unknown }) => void
  /** Called for malformed frames without tearing down the connection. */
  onMalformed?: (reason: string, raw?: string) => void
  /** Called for heartbeat comments/system activity; not a business sync. */
  onActivity?: () => void
}

function parseRetryAfter(value: string | null): number | undefined {
  if (!value) return undefined
  const seconds = Number(value)
  if (Number.isFinite(seconds) && seconds >= 0) return seconds * 1000
  const at = Date.parse(value)
  if (Number.isFinite(at)) return Math.max(0, at - Date.now())
  return undefined
}

/**
 * Open one authenticated SSE connection using fetch (Authorization header,
 * never a token in the URL) and pump frames until the response ends, the
 * AbortSignal fires, or an HTTP error is thrown.
 *
 * The caller owns reconnection/backoff; this function performs one attempt.
 */
export async function connectSse(
  url: string,
  options: {
    signal: AbortSignal
    lastEventId?: string | null
    callbacks: StreamCallbacks
  }
): Promise<void> {
  const headers = new Headers({
    Accept: 'text/event-stream',
  })
  if (options.lastEventId) headers.set('Last-Event-ID', options.lastEventId)

  const response = await authFetch(url, {
    method: 'GET',
    headers,
    cache: 'no-store',
    signal: options.signal,
  })

  if (!response.ok) {
    const error = new StreamHttpError(
      `stream request failed (${response.status})`,
      response.status,
      parseRetryAfter(response.headers.get('Retry-After'))
    )
    // Drain/cancel the error body so the connection can be reused.
    try {
      await response.body?.cancel()
    } catch {
      // ignore
    }
    throw error
  }

  const contentType = response.headers.get('content-type') ?? ''
  if (!contentType.toLowerCase().includes('text/event-stream')) {
    try {
      await response.body?.cancel()
    } catch {
      // ignore
    }
    // A reverse proxy that buffers or rewrites the stream often returns HTML
    // with a 200; treat it as a protocol failure so the caller can fall back.
    throw new StreamHttpError(
      `unexpected stream content-type: ${contentType || 'unknown'}`,
      200
    )
  }

  options.callbacks.onOpen?.(response)
  if (!response.body) {
    throw new StreamHttpError('stream response body is empty', 200)
  }

  await readSseBody(response.body, {
    onFrame(frame: SseFrame) {
      if (frame.data === '') {
        options.callbacks.onActivity?.()
        return
      }
      let data: unknown
      try {
        data = JSON.parse(frame.data)
      } catch {
        options.callbacks.onMalformed?.('invalid JSON', frame.data)
        return
      }
      options.callbacks.onEvent({
        event: frame.event,
        id: frame.id,
        data,
      })
    },
    onComment: () => options.callbacks.onActivity?.(),
    onActivity: () => options.callbacks.onActivity?.(),
    onError: (code, detail) =>
      options.callbacks.onMalformed?.(`${code}: ${detail}`),
  })
}
