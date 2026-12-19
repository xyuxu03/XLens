import { request, type RequestOptions } from './http'
import { fetchListScansPaged } from './scan'

/** List projects (GET /projects) — bare array. */
export function fetchListProjects(options?: RequestOptions) {
  return request<Api.Project.Project[]>({
    url: '/projects',
    signal: options?.signal,
  })
}

function projectRequestStatus(error: unknown): number | undefined {
  if (!error || typeof error !== 'object') return undefined
  const candidate = error as {
    status?: number
    response?: { status?: number }
  }
  return candidate.response?.status ?? candidate.status
}

/**
 * Compatibility fallback for older servers without /projects/scan-counts:
 * one bounded list request per project (parallel) returns the same map.
 */
export async function fetchProjectScanCountsLegacy(
  projectIds?: string[],
  options?: RequestOptions
): Promise<Api.Project.ScanCounts> {
  const ids =
    projectIds ??
    (await fetchListProjects(options)).map((project) => project.id)
  const pages = await Promise.all(
    ids.map((id) =>
      fetchListScansPaged(
        { project_id: id, limit: 1, offset: 0, with_total: true },
        options
      )
    )
  )
  const counts: Api.Project.ScanCounts = {}
  ids.forEach((id, index) => {
    counts[id] = pages[index]?.total ?? 0
  })
  return counts
}

/**
 * Scan task counts aggregated by project (GET /projects/scan-counts).
 * Returns `{ [projectId]: count }` including every status; one request
 * replaces the previous per-project `useQueries` fan-out. Older servers fall
 * back to per-project list totals on 404/405/501.
 */
export async function fetchProjectScanCounts(
  options?: RequestOptions
): Promise<Api.Project.ScanCounts> {
  try {
    return await request<Api.Project.ScanCounts>({
      url: '/projects/scan-counts',
      signal: options?.signal,
    })
  } catch (error) {
    const status = projectRequestStatus(error)
    if (status === 404 || status === 405 || status === 501) {
      return fetchProjectScanCountsLegacy(undefined, options)
    }
    throw error
  }
}

export function fetchGetProject(id: string, options?: RequestOptions) {
  return request<Api.Project.Project>({
    url: `/projects/${id}`,
    signal: options?.signal,
  })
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
