import { request } from '../request';

/** list audit entries (system_admin only), paginated envelope */
export function fetchAuditLogs(params: Api.Audit.ListParams) {
  return request<Api.Audit.ListResponse>({ url: '/audit-logs', params: { ...params, with_total: 1 } });
}
