import { request } from './http'

/** Custom (project-scoped) scan policies. */
export function fetchListCustomPolicies(params?: { project_id?: string }) {
  return request<Api.Policy.CustomPolicy[]>({
    url: '/policies/custom',
    params,
  })
}

export function fetchGetCustomPolicy(
  ref: string,
  params?: { project_id?: string }
) {
  return request<Api.Policy.CustomPolicy>({
    url: `/policies/custom/${encodeURIComponent(ref)}`,
    params,
  })
}

export function fetchCreateCustomPolicy(data: Api.Policy.CustomPolicyRequest) {
  return request<Api.Policy.CustomPolicy>({
    url: '/policies/custom',
    method: 'post',
    data,
  })
}

export function fetchUpdateCustomPolicy(
  ref: string,
  data: Api.Policy.CustomPolicyRequest
) {
  return request<Api.Policy.CustomPolicy>({
    url: `/policies/custom/${encodeURIComponent(ref)}`,
    method: 'put',
    data,
  })
}

export function fetchDeleteCustomPolicy(
  ref: string,
  params?: { project_id?: string }
) {
  return request<null>({
    url: `/policies/custom/${encodeURIComponent(ref)}`,
    method: 'delete',
    params,
  })
}
