import { request } from '../request';

/** MIIT ICP filing lookup (GET /icp?domain=…) */
export function fetchICP(domain: string) {
  return request<Api.Enrich.ICPResult>({ url: '/icp', params: { domain } });
}

/** create an asynchronous ICP lookup task */
export function fetchCreateICPTask(data: Api.Enrich.CreateTaskRequest) {
  return request<Api.Enrich.Task>({ url: '/icp/tasks', method: 'post', data });
}

/** list ICP tasks (GET /icp/tasks) */
export function fetchListICPTasks(params?: { status?: string; q?: string; limit?: number; offset?: number }) {
  return request<Api.Enrich.TaskList>({ url: '/icp/tasks', params });
}

/** one ICP task with its records (GET /icp/tasks/:id) */
export function fetchGetICPTask(id: string) {
  return request<Api.Enrich.Task>({ url: `/icp/tasks/${encodeURIComponent(id)}` });
}

export function fetchStopICPTask(id: string) {
  return request<Api.Enrich.Task>({ url: `/icp/tasks/${encodeURIComponent(id)}/stop`, method: 'post' });
}

export function fetchRetryICPTask(id: string) {
  return request<Api.Enrich.Task>({ url: `/icp/tasks/${encodeURIComponent(id)}/retry`, method: 'post' });
}

export function fetchDeleteICPTask(id: string) {
  return request<null>({ url: `/icp/tasks/${encodeURIComponent(id)}`, method: 'delete' });
}

/** apply stop|retry|delete to multiple tasks */
export function fetchBatchICPTasks(action: 'stop' | 'retry' | 'delete', ids: string[]) {
  return request<Api.Enrich.TaskBatchResult>({ url: '/icp/tasks/batch', method: 'post', data: { action, ids } });
}

/** combined CSV export of several tasks */
export function fetchBatchExportICPTasks(ids: string[]) {
  return request<Blob, 'blob'>({
    url: '/icp/tasks/batch_export',
    method: 'post',
    data: { ids },
    responseType: 'blob'
  });
}

/** export task records as CSV (default) or JSON */
export function fetchExportICPTask(id: string, format: 'csv' | 'json' = 'csv') {
  return request<Blob, 'blob'>({
    url: `/icp/tasks/${encodeURIComponent(id)}/export`,
    params: { format },
    responseType: 'blob'
  });
}
