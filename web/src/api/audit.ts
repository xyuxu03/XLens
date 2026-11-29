import { request } from './http'

/** List audit entries (system_admin only), paginated envelope. */
export function fetchAuditLogs(params: Api.Audit.ListParams) {
  return request<Api.Audit.ListResponse>({
    url: '/audit-logs',
    params: { ...params, with_total: 1 },
  })
}

/** Delete selected audit entries (system_admin only). */
export function deleteAuditLogs(ids: string[]) {
  return request<{ deleted: number }>({
    url: '/audit-logs/delete',
    method: 'post',
    data: { ids },
  })
}
