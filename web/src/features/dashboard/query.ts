import { useQuery } from '@tanstack/react-query'
import { fetchDashboardOverview, fetchSystemHealth, queryKeys } from '@/api'
import { projectListOptions } from '@/lib/query/query-options'
import { QUERY_POLICIES, withQueryPolicy } from '@/lib/query/query-policy'

/** 总览聚合：12s 轮询，保证任务/资产数据接近实时；后台标签页不轮询。 */
export function useDashboardOverview(
  projectId?: string,
  days: 7 | 30 = 7,
  options: { live?: boolean } = {}
) {
  const live = options.live ?? false
  return useQuery({
    queryKey: [
      ...queryKeys.dashboard.overview({ project_id: projectId, days }),
    ],
    queryFn: ({ signal }) =>
      fetchDashboardOverview({ project_id: projectId, days }, { signal }),
    ...withQueryPolicy(QUERY_POLICIES.dashboard),
    refetchInterval: live ? 60_000 : QUERY_POLICIES.dashboard.refetchInterval,
  })
}

/** 系统健康：15s 轮询；后台标签页暂停。 */
export function useSystemHealth(options: { live?: boolean } = {}) {
  const live = options.live ?? false
  return useQuery({
    queryKey: queryKeys.system.health(),
    queryFn: ({ signal }) => fetchSystemHealth({ signal }),
    ...withQueryPolicy(QUERY_POLICIES.systemHealth),
    refetchInterval: live
      ? 60_000
      : QUERY_POLICIES.systemHealth.refetchInterval,
  })
}

/** 项目下拉（复用项目列表缓存） */
export function useDashboardProjects() {
  return useQuery(projectListOptions())
}
