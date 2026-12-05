import { useQuery } from '@tanstack/react-query'
import { fetchListEndpointsPaged, fetchListProjects, queryKeys } from '@/api'

/** 端点/API 列表（服务端分页 + with_total） */
export function useEndpointsList(params: Api.Endpoint.EndpointQuery) {
  return useQuery({
    queryKey: queryKeys.endpoints.list(params),
    queryFn: () => fetchListEndpointsPaged(params),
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
