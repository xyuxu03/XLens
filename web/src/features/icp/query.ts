import { useQuery } from '@tanstack/react-query'
import { fetchGetICPTask, fetchICP, fetchListICPTasks, queryKeys } from '@/api'
import { projectListOptions } from '@/lib/query/query-options'
import { QUERY_POLICIES, withQueryPolicy } from '@/lib/query/query-policy'

/** 同步 ICP 查询：提交关键字后请求，结果缓存 5 分钟。 */
export function useICPLookup(domain: string) {
  return useQuery({
    queryKey: queryKeys.icp.lookup(domain),
    queryFn: ({ signal }) => fetchICP(domain, { signal }),
    enabled: domain.length > 0,
    ...withQueryPolicy(QUERY_POLICIES.userInfo),
    retry: false,
  })
}

/** 异步 ICP 任务列表：有运行中/等待中任务时轮询（后台标签页暂停）。 */
export function useICPTasks(params: Api.Enrich.TaskQuery) {
  return useQuery({
    queryKey: queryKeys.icp.tasks(params),
    queryFn: ({ signal }) => fetchListICPTasks(params, { signal }),
    placeholderData: (previous) => previous,
    ...withQueryPolicy(QUERY_POLICIES.activeScanList),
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

/** 单个异步任务详情（含记录）：运行中按 3s 轮询，终态停止。 */
export function useICPTask(id?: string) {
  return useQuery({
    queryKey: queryKeys.icp.task(id ?? ''),
    queryFn: ({ signal }) => fetchGetICPTask(id!, { signal }),
    enabled: Boolean(id),
    ...withQueryPolicy(QUERY_POLICIES.activeScanDetail),
    refetchInterval: (query) => {
      const status = query.state.data?.status
      return status === 'running' || status === 'pending' ? 3_000 : false
    },
  })
}

/** 项目下拉选项（复用项目列表缓存）。 */
export function useICPProjects() {
  return useQuery(projectListOptions())
}
