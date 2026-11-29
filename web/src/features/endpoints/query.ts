import { useQuery } from '@tanstack/react-query'
import {
  fetchAIEndpointCandidates,
  fetchListAPIs,
  fetchListAssetsPaged,
  fetchListEndpointsPaged,
  fetchListProjects,
  queryKeys,
} from '@/api'

/** 端点/API 列表（服务端分页 + with_total） */
export function useEndpointsList(params: Api.Endpoint.EndpointQuery) {
  return useQuery({
    queryKey: queryKeys.endpoints.list(params),
    queryFn: () => fetchListEndpointsPaged(params),
    placeholderData: (previous) => previous,
  })
}

/** 权威 API 清单（openapi / graphql） */
export function useAPIs(projectId?: string) {
  return useQuery({
    queryKey: [...queryKeys.endpoints.apis({ project_id: projectId }), 'list'],
    queryFn: () => fetchListAPIs({ project_id: projectId, limit: 200 }),
    staleTime: 30_000,
  })
}

/** AI 端点候选（只读） */
export function useEndpointCandidates(params: {
  project_id?: string
  limit: number
  offset: number
}) {
  return useQuery({
    queryKey: [
      ...queryKeys.ai.candidates(params),
      'endpoint-candidates',
    ] as const,
    queryFn: () => fetchAIEndpointCandidates(params),
    placeholderData: (previous) => previous,
  })
}

/** 项目下拉 */
export function useEndpointProjects() {
  return useQuery({
    queryKey: queryKeys.projects.list(),
    queryFn: fetchListProjects,
    staleTime: 60_000,
  })
}

/** AI JS 分析可选的 Web 目标（webapp + url） */
export function useWebTargets(projectId?: string) {
  return useQuery({
    queryKey: queryKeys.assets.list({
      type: 'webapp,url',
      project_id: projectId,
      limit: 100,
    }),
    queryFn: () =>
      fetchListAssetsPaged({
        type: 'webapp,url',
        project_id: projectId,
        limit: 100,
        offset: 0,
      }),
    staleTime: 30_000,
  })
}
