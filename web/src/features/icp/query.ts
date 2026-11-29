import { useQuery } from '@tanstack/react-query'
import {
  fetchICP,
  fetchGetICPTask,
  fetchListICPTasks,
  fetchListProjects,
  queryKeys,
} from '@/api'

/** 同步 ICP 查询：提交关键字后请求，结果缓存 5 分钟。 */
export function useICPLookup(domain: string) {
  return useQuery({
    queryKey: queryKeys.icp.lookup(domain),
    queryFn: () => fetchICP(domain),
    enabled: domain.length > 0,
    staleTime: 5 * 60_000,
    retry: false,
  })
}

/** 异步 ICP 任务列表：有运行中/等待中任务时每 3 秒轮询。 */
export function useICPTasks(params: Api.Enrich.TaskQuery) {
  return useQuery({
    queryKey: queryKeys.icp.tasks(params),
    queryFn: () => fetchListICPTasks(params),
    placeholderData: (previous) => previous,
    refetchInterval: (query) => {
      const items = query.state.data?.items ?? []
      return items.some(
        (item) => item.status === 'running' || item.status === 'pending'
      )
        ? 3_000
        : false
    },
  })
}

/** 单个异步任务详情（含记录）。 */
export function useICPTask(id?: string) {
  return useQuery({
    queryKey: queryKeys.icp.task(id ?? ''),
    queryFn: () => fetchGetICPTask(id!),
    enabled: Boolean(id),
    staleTime: 5_000,
  })
}

/** 项目下拉选项。 */
export function useICPProjects() {
  return useQuery({
    queryKey: queryKeys.projects.list(),
    queryFn: fetchListProjects,
    staleTime: 60_000,
  })
}
