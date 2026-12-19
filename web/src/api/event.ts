import { request, type RequestOptions } from './http'

/** Scan event replay (GET /scans/:id/events?since&limit) — bare array. */
export function fetchScanEvents(
  scanId: string,
  since = 0,
  limit = 200,
  options?: RequestOptions
) {
  return request<Api.Event.ScanEvent[]>({
    url: `/scans/${scanId}/events`,
    params: { since, limit },
    signal: options?.signal,
  })
}

export type ScanEventWindowParams = {
  limit?: number
  /** exclusive `seq` cursor (decimal string); mutually exclusive with after */
  before?: string
  /** exclusive `seq` cursor (decimal string); mutually exclusive with before */
  after?: string
}

/**
 * Bounded history window (GET /scans/:id/events/window). Returns events
 * oldest -> newest; `seq` values are decimal strings to survive BIGSERIAL.
 */
export function fetchScanEventWindow(
  scanId: string,
  opts: ScanEventWindowParams = {},
  options?: RequestOptions
) {
  if (opts.before && opts.after) {
    return Promise.reject(new Error('before and after are mutually exclusive'))
  }
  const params: Record<string, string | number> = { limit: opts.limit ?? 300 }
  if (opts.before) params.before = String(opts.before)
  else if (opts.after) params.after = String(opts.after)
  return request<Api.Event.EventWindow>({
    url: `/scans/${scanId}/events/window`,
    params,
    signal: options?.signal,
  })
}
