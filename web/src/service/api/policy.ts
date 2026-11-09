import { request } from '../request';

export interface CustomPolicyQuery {
  project_id: string;
}

/** List project-owned reusable scan policies (GET /policies/custom?project_id=). */
export function fetchListCustomPolicies(params: CustomPolicyQuery) {
  return request<Api.Policy.CustomPolicy[]>({ url: '/policies/custom', params });
}

/** Get a project policy by id or name. */
export function fetchGetCustomPolicy(ref: string, params: CustomPolicyQuery) {
  return request<Api.Policy.CustomPolicy>({ url: `/policies/custom/${encodeURIComponent(ref)}`, params });
}

/** Create a project policy. */
export function fetchCreateCustomPolicy(data: Api.Policy.CustomPolicyRequest) {
  return request<Api.Policy.CustomPolicy>({ url: '/policies/custom', method: 'post', data });
}

/** Replace the mutable fields of a project policy. */
export function fetchUpdateCustomPolicy(ref: string, data: Api.Policy.CustomPolicyRequest) {
  return request<Api.Policy.CustomPolicy>({
    url: `/policies/custom/${encodeURIComponent(ref)}`,
    method: 'put',
    params: { project_id: data.project_id },
    data
  });
}

/** Delete a project policy by id or name. */
export function fetchDeleteCustomPolicy(ref: string, params: CustomPolicyQuery) {
  return request<null>({ url: `/policies/custom/${encodeURIComponent(ref)}`, method: 'delete', params });
}
