import { request, type RequestOptions } from './http'

/** Built-in policy presets (GET /policies). */
export function fetchListPolicies(options?: RequestOptions) {
  return request<Api.Meta.PoliciesResponse>({
    url: '/policies',
    signal: options?.signal,
  })
}

/** Discovery strategies (GET /strategies). */
export function fetchListStrategies(options?: RequestOptions) {
  return request<Api.Meta.StrategiesResponse>({
    url: '/strategies',
    signal: options?.signal,
  })
}

/** Capability registry + platform flags (GET /capabilities). */
export function fetchGetCapabilities(options?: RequestOptions) {
  return request<Api.Meta.CapabilitiesResponse>({
    url: '/capabilities',
    signal: options?.signal,
  })
}

/** Dispatch one profile query by kind (the param name depends on kind). */
export function fetchGetProfile(
  kind: Api.Meta.ProfileKind,
  subject: string,
  projectId?: string,
  limit?: number,
  options?: RequestOptions
) {
  const params: Record<string, unknown> = { project_id: projectId, limit }
  const keyByKind: Record<Api.Meta.ProfileKind, string> = {
    domain: 'root',
    ip: 'ip',
    cidr: 'cidr',
    webapp: 'origin',
    service: 'service',
  }
  params[keyByKind[kind]] = subject
  return request<Api.Meta.Profile>({
    url: `/profiles/${kind}`,
    params,
    signal: options?.signal,
  })
}
