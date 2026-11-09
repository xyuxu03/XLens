import { request } from '../request';

/** Full-data dashboard overview (GET /dashboard/overview?project_id&days). */
export function fetchDashboardOverview(params?: Api.Dashboard.OverviewParams) {
  return request<Api.Dashboard.Overview>({ url: '/dashboard/overview', params });
}

/** Newest-first global events; omit before_seq to start at the newest row. */
export function fetchDashboardRecentEvents(params?: Omit<Api.Dashboard.EventParams, 'since_seq'>) {
  return request<Api.Event.ScanEvent[]>({ url: '/events', params });
}

/** Oldest-first global events after since_seq, for incremental polling. */
export function fetchDashboardLatestEvents(params?: Omit<Api.Dashboard.EventParams, 'before_seq'>) {
  return request<Api.Event.ScanEvent[]>({ url: '/events', params });
}
