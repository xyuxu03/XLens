import { authFetchBlob } from './auth-fetch'
import { apiUrl } from './base-url'
import { request, type RequestOptions } from './http'

/** Synchronous MIIT ICP lookup (single value). */
export function fetchICP(domain: string, options?: RequestOptions) {
  return request<Api.Enrich.ICPResult>({
    url: '/icp',
    params: { domain },
    signal: options?.signal,
  })
}

/** Asynchronous ICP task list (GET /icp/tasks). */
export function fetchListICPTasks(
  params?: Api.Enrich.TaskQuery,
  options?: RequestOptions
) {
  return request<Api.Enrich.TaskList>({
    url: '/icp/tasks',
    params,
    signal: options?.signal,
  })
}

export function fetchCreateICPTask(data: Api.Enrich.CreateTaskRequest) {
  return request<Api.Enrich.Task>({
    url: '/icp/tasks',
    method: 'post',
    data,
  })
}

export function fetchGetICPTask(id: string, options?: RequestOptions) {
  return request<Api.Enrich.Task>({
    url: `/icp/tasks/${encodeURIComponent(id)}`,
    signal: options?.signal,
  })
}

export function fetchStopICPTask(id: string) {
  return request<Api.Enrich.Task>({
    url: `/icp/tasks/${encodeURIComponent(id)}/stop`,
    method: 'post',
  })
}

export function fetchRetryICPTask(id: string) {
  return request<Api.Enrich.Task>({
    url: `/icp/tasks/${encodeURIComponent(id)}/retry`,
    method: 'post',
  })
}

export function fetchDeleteICPTask(id: string) {
  return request<null>({
    url: `/icp/tasks/${encodeURIComponent(id)}`,
    method: 'delete',
  })
}

/** Batch stop / retry / delete; each row reports its own result. */
export function fetchBatchICPTasks(data: Api.Enrich.TaskBatchRequest) {
  return request<Api.Enrich.TaskBatchResult>({
    url: '/icp/tasks/batch',
    method: 'post',
    data,
  })
}

/** Download one task's records as CSV (or JSON) via authFetch. */
export function fetchExportICPTask(id: string, format: 'csv' | 'json' = 'csv') {
  return authFetchBlob(
    apiUrl(`/icp/tasks/${encodeURIComponent(id)}/export`, { format })
  )
}

/** Download selected tasks as one CSV via authFetch. */
export function fetchBatchExportICPTasks(ids: string[]) {
  return authFetchBlob(apiUrl('/icp/tasks/batch_export'), {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ ids }),
  })
}
