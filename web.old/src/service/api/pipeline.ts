import { request } from '../request';

/** list user-defined pipelines (GET /pipelines/custom, ?project_id=) */
export function fetchListCustomPipelines(params?: { project_id?: string }) {
  return request<Api.Pipeline.Detail[]>({ url: '/pipelines/custom', params });
}
