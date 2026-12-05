import { request } from './http'

/**
 * 页面 / JS 监控 (/page-watches) 与观测历史。
 *
 * 状态与观测元数据所有角色可读；原始正文 / diff 仅 admin
 * （后端 403 viewer，前端同样隐藏入口，不重复判断）。
 * interval_seconds 在请求与响应中都是整数秒（公开 API 统一单位）。
 */

/** List watches (GET /page-watches?project_id…). */
export function fetchListPageWatches(params: Api.PageWatch.WatchListParams) {
  return request<Api.PageWatch.Watch[] | Api.PageWatch.WatchListPage>({
    url: '/page-watches',
    params: {
      project_id: params.project_id,
      limit: params.limit,
      offset: params.offset,
      with_total: params.with_total ? 1 : undefined,
    },
  })
}

/** Create a watch (POST /page-watches). interval_seconds is whole seconds. */
export function fetchCreatePageWatch(data: Api.PageWatch.CreateWatchRequest) {
  return request<Api.PageWatch.Watch>({
    url: '/page-watches',
    method: 'post',
    data,
  })
}

/** Partial update (PUT /page-watches/:id?project_id=). */
export function fetchUpdatePageWatch(
  id: string,
  projectId: string,
  data: Api.PageWatch.UpdateWatchRequest
) {
  return request<Api.PageWatch.Watch>({
    url: `/page-watches/${encodeURIComponent(id)}`,
    method: 'put',
    params: { project_id: projectId },
    data,
  })
}

/** Delete a watch (DELETE /page-watches/:id?project_id=). */
export function fetchDeletePageWatch(id: string, projectId: string) {
  return request<{ deleted: boolean }>({
    url: `/page-watches/${encodeURIComponent(id)}`,
    method: 'delete',
    params: { project_id: projectId },
  })
}

/** Enable or disable a watch (POST /page-watches/:id/enable|disable). */
export function fetchSetPageWatchEnabled(
  id: string,
  projectId: string,
  enabled: boolean
) {
  return request<Api.PageWatch.Watch>({
    url: `/page-watches/${encodeURIComponent(id)}/${enabled ? 'enable' : 'disable'}`,
    method: 'post',
    params: { project_id: projectId },
  })
}

/** Observation history metadata (GET .../observations). No bodies inside. */
export function fetchListWatchObservations(
  id: string,
  params: Api.PageWatch.ObservationListParams
) {
  return request<
    Api.PageWatch.Observation[] | Api.PageWatch.ObservationListPage
  >({
    url: `/page-watches/${encodeURIComponent(id)}/observations`,
    params: {
      project_id: params.project_id,
      limit: params.limit,
      offset: params.offset,
      with_total: params.with_total ? 1 : undefined,
    },
  })
}

/** Latest fetched body (admin only; viewer gets 403 from the backend). */
export function fetchWatchLatestContent(id: string, projectId: string) {
  return request<Api.PageWatch.LatestContent>({
    url: `/page-watches/${encodeURIComponent(id)}/observations/latest/content`,
    params: { project_id: projectId },
  })
}

/** One observation body (admin only). */
export function fetchWatchObservationContent(
  id: string,
  observationId: number,
  projectId: string
) {
  return request<Api.PageWatch.ObservationContent>({
    url: `/page-watches/${encodeURIComponent(id)}/observations/${observationId}/content`,
    params: { project_id: projectId },
  })
}

/** Bounded diff between two observations (admin only). from/to default to
 * the two latest observations. */
export function fetchWatchDiff(id: string, params: Api.PageWatch.DiffParams) {
  return request<Api.PageWatch.DiffResult>({
    url: `/page-watches/${encodeURIComponent(id)}/diff`,
    params: {
      project_id: params.project_id,
      from: params.from,
      to: params.to,
      lines: params.lines,
    },
  })
}
