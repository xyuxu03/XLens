import { request } from './http'

/** Scan event replay (GET /scans/:id/events?since&limit) — bare array. */
export function fetchScanEvents(scanId: string, since = 0, limit = 200) {
  return request<Api.Event.ScanEvent[]>({
    url: `/scans/${scanId}/events`,
    params: { since, limit },
  })
}
