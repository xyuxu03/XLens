import { request } from './http'

/** List projects (GET /projects) — bare array. */
export function fetchListProjects() {
  return request<Api.Project.Project[]>({ url: '/projects' })
}

export function fetchGetProject(id: string) {
  return request<Api.Project.Project>({ url: `/projects/${id}` })
}

export function fetchCreateProject(data: Api.Project.CreateProject) {
  return request<Api.Project.Project>({
    url: '/projects',
    method: 'post',
    data,
  })
}

export function fetchUpdateProjectScope(
  id: string,
  data: Api.Project.UpdateProjectScope
) {
  return request<Api.Project.Project>({
    url: `/projects/${id}/scope`,
    method: 'patch',
    data,
  })
}

export function fetchUpdateProjectGroup(id: string, group: string) {
  return request<Api.Project.Project>({
    url: `/projects/${id}/group`,
    method: 'patch',
    data: { group },
  })
}

export function fetchUpdateProjectAuth(
  id: string,
  data: Api.Project.UpdateProjectAuth
) {
  return request<Api.Project.Project>({
    url: `/projects/${id}/auth`,
    method: 'patch',
    data,
  })
}

export function fetchUpdateProjectEgress(
  id: string,
  egressPolicy: Api.Project.EgressPolicy
) {
  return request<Api.Project.Project>({
    url: `/projects/${id}/egress`,
    method: 'patch',
    data: { egress_policy: egressPolicy },
  })
}

/** Cascades assets/scans/schedules on the backend. */
export function fetchDeleteProject(id: string) {
  return request<null>({ url: `/projects/${id}`, method: 'delete' })
}
