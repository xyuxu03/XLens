import { request } from '../request';

/** MIIT ICP filing lookup (GET /icp?domain=…) */
export function fetchICP(domain: string) {
  return request<Api.Enrich.ICPResult>({ url: '/icp', params: { domain } });
}
