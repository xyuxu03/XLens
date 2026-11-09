import { request } from '../request';

/** list projects (GET /projects) — bare array */
export function fetchListProjects() {
  return request<Api.Project.Project[]>({ url: '/projects' });
}

/** get project (GET /projects/:id) */
export function fetchGetProject(id: string) {
  return request<Api.Project.Project>({ url: `/projects/${id}` });
}

/** create project (POST /projects) */
export function fetchCreateProject(data: Api.Project.CreateProject) {
  return request<Api.Project.Project>({ url: '/projects', method: 'post', data });
}

/** update project scope (PATCH /projects/:id/scope) */
export function fetchUpdateProjectScope(id: string, data: Api.Project.UpdateProjectScope) {
  return request<Api.Project.Project>({ url: `/projects/${id}/scope`, method: 'patch', data });
}

export function fetchUpdateProjectGroup(id: string, group: string) {
  return request<Api.Project.Project>({ url: `/projects/${id}/group`, method: 'patch', data: { group } });
}

/** update project auth material (PATCH /projects/:id/auth) */
export function fetchUpdateProjectAuth(id: string, data: Api.Project.UpdateProjectAuth) {
  return request<Api.Project.Project>({ url: `/projects/${id}/auth`, method: 'patch', data });
}

/** update project egress policy (PATCH /projects/:id/egress) */
export function fetchUpdateProjectEgress(id: string, egressPolicy: Api.Project.EgressPolicy) {
  return request<Api.Project.Project>({ url: `/projects/${id}/egress`, method: 'patch', data: { egress_policy: egressPolicy } });
}

/** delete project (DELETE /projects/:id) — cascades assets/scans/schedules */
export function fetchDeleteProject(id: string) {
  return request<null>({ url: `/projects/${id}`, method: 'delete' });
}
