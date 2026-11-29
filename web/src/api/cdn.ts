import { request } from './http'

export function fetchCDNRules() {
  return request<{ items: Api.Rules.CDNRule[]; total: number }>({
    url: '/rules/cdns',
  })
}

export function fetchGetCDNRule(id: string) {
  return request<Api.Rules.CDNRule>({
    url: `/rules/cdns/${encodeURIComponent(id)}`,
  })
}

export function fetchCreateCDNRule(data: Api.Rules.CDNRuleWriteRequest) {
  return request<Api.Rules.CDNRule>({
    url: '/rules/cdns',
    method: 'post',
    data,
  })
}

export function fetchUpdateCDNRule(
  id: string,
  data: Api.Rules.CDNRuleWriteRequest
) {
  return request<Api.Rules.CDNRule>({
    url: `/rules/cdns/${encodeURIComponent(id)}`,
    method: 'put',
    data,
  })
}

export function fetchDeleteCDNRule(id: string) {
  return request<{ deleted: number }>({
    url: `/rules/cdns/${encodeURIComponent(id)}`,
    method: 'delete',
  })
}

export function fetchDeleteCDNRules(ids: string[]) {
  return request<{ deleted: number }>({
    url: '/rules/cdns/delete',
    method: 'post',
    data: { ids },
  })
}

export function fetchTestCDNRule(data: { ips: string[]; cnames: string[] }) {
  return request<{ matched: boolean; provider: string }>({
    url: '/rules/cdns/test',
    method: 'post',
    data,
  })
}
