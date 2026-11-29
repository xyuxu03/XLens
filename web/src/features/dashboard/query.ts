import { useQuery } from '@tanstack/react-query'
import {
  fetchDashboardOverview,
  fetchListProjects,
  fetchSystemHealth,
  queryKeys,
} from '@/api'

/** 总览聚合：12s 轮询，保证任务/资产数据接近实时 */
export function useDashboardOverview(projectId?: string, days: 7 | 30 = 7) {
  return useQuery({
    queryKey: [
      ...queryKeys.dashboard.overview({ project_id: projectId, days }),
    ],
    queryFn: () => fetchDashboardOverview({ project_id: projectId, days }),
    refetchInterval: 12_000,
  })
}

/** 系统健康：15s 轮询 */
export function useSystemHealth() {
  return useQuery({
    queryKey: queryKeys.system.health(),
    queryFn: fetchSystemHealth,
    refetchInterval: 15_000,
  })
}

/** 项目下拉 */
export function useDashboardProjects() {
  return useQuery({
    queryKey: queryKeys.projects.list(),
    queryFn: fetchListProjects,
    staleTime: 60_000,
  })
}
