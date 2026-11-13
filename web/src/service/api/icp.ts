import { request } from '../request';

/** MIIT ICP filing lookup (GET /icp?domain=…) — 同步单值查询 */
export function fetchICP(domain: string) {
  return request<Api.Enrich.ICPResult>({ url: '/icp', params: { domain } });
}
