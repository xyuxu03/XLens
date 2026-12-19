import axios, { type AxiosError } from 'axios'

/** Error raised by the native-fetch paths (SSE, blobs, multipart uploads). */
export class ApiError extends Error {
  readonly status: number
  readonly body?: unknown

  constructor(status: number, message: string, body?: unknown) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.body = body
  }
}

function readMessage(body: unknown): string | undefined {
  if (typeof body === 'string') return body || undefined
  if (!body || typeof body !== 'object') return undefined

  const record = body as Record<string, unknown>
  const message = record.error ?? record.message ?? record.detail
  return typeof message === 'string' ? message : undefined
}

/** Parse a non-2xx fetch response into an ApiError without losing the body. */
export async function apiErrorFromResponse(
  response: Response
): Promise<ApiError> {
  const text = await response.text().catch(() => '')
  let body: unknown = text

  try {
    body = text ? JSON.parse(text) : undefined
  } catch {
    // Plain-text proxy/backend errors are valid here.
  }

  return new ApiError(
    response.status,
    readMessage(body) || `请求失败：HTTP ${response.status}`,
    body
  )
}

/**
 * True when an error was produced by an aborted request (React Query
 * cancellation, route change, unmount). These are expected and must never
 * surface as a toast.
 */
export function isRequestCanceled(error: unknown): boolean {
  if (axios.isCancel(error)) return true
  if (!error || typeof error !== 'object') return false

  const candidate = error as { code?: unknown; name?: unknown }
  return (
    candidate.code === 'ERR_CANCELED' ||
    candidate.name === 'CanceledError' ||
    candidate.name === 'AbortError'
  )
}

/** Keep AxiosError, but surface the backend's `{error}` message. */
export function normalizeAxiosError(error: AxiosError): AxiosError {
  const message = readMessage(error.response?.data)
  if (message) error.message = message
  return error
}
