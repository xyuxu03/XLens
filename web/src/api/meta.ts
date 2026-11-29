import { request } from './http'

/** Built-in policy presets (GET /policies). */
export function fetchListPolicies() {
  return request<Api.Meta.PoliciesResponse>({ url: '/policies' })
}

/** Pipeline templates (GET /pipelines). */
export function fetchListPipelines() {
  return request<Api.Meta.PipelinesResponse>({ url: '/pipelines' })
}

/** Discovery strategies (GET /strategies). */
export function fetchListStrategies() {
  return request<Api.Meta.StrategiesResponse>({ url: '/strategies' })
}

/** Capability registry + platform flags (GET /capabilities). */
export function fetchGetCapabilities() {
  return request<Api.Meta.CapabilitiesResponse>({ url: '/capabilities' })
}

export function fetchDomainProfile(params: {
  project_id?: string
  root: string
  limit?: number
}) {
  return request<Api.Meta.Profile>({ url: '/profiles/domain', params })
}

export function fetchIPProfile(params: {
  project_id?: string
  ip: string
  limit?: number
}) {
  return request<Api.Meta.Profile>({ url: '/profiles/ip', params })
}

export function fetchCIDRProfile(params: {
  project_id?: string
  cidr: string
  limit?: number
}) {
  return request<Api.Meta.Profile>({ url: '/profiles/cidr', params })
}

export function fetchWebAppProfile(params: {
  project_id?: string
  origin: string
  limit?: number
}) {
  return request<Api.Meta.Profile>({ url: '/profiles/webapp', params })
}

export function fetchServiceProfile(params: {
  project_id?: string
  service: string
  limit?: number
}) {
  return request<Api.Meta.Profile>({ url: '/profiles/service', params })
}

/** Dispatch one profile query by kind (the param name depends on kind). */
export function fetchGetProfile(
  kind: Api.Meta.ProfileKind,
  subject: string,
  projectId?: string,
  limit?: number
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
  return request<Api.Meta.Profile>({ url: `/profiles/${kind}`, params })
}
