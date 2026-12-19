import { request, type RequestOptions } from './http'

/** Full-data dashboard overview. */
export function fetchDashboardOverview(
  params?: Api.Dashboard.OverviewParams,
  options?: RequestOptions
) {
  return request<Api.Dashboard.Overview>({
    url: '/dashboard/overview',
    params,
    signal: options?.signal,
  })
}

/** Newest-first global events; omit before_seq to start at the newest row. */
export function fetchDashboardRecentEvents(
  params?: Omit<Api.Dashboard.EventParams, 'since_seq'>,
  options?: RequestOptions
) {
  return request<Api.Event.ScanEvent[]>({
    url: '/events',
    params,
    signal: options?.signal,
  })
}

/** Oldest-first global events after since_seq, for incremental polling. */
export function fetchDashboardLatestEvents(
  params?: Omit<Api.Dashboard.EventParams, 'before_seq'>,
  options?: RequestOptions
) {
  return request<Api.Event.ScanEvent[]>({
    url: '/events',
    params,
    signal: options?.signal,
  })
}
