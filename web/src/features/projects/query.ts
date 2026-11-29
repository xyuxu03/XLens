import { useQueries, useQuery } from '@tanstack/react-query'
import {
  fetchGetDefaultProxy,
  fetchGetProject,
  fetchListProjects,
  fetchListProxies,
  fetchListScansPaged,
  queryKeys,
} from '@/api'
import { PLATFORM_DEFAULT_PROXY_VALUE } from './utils'

/** 项目列表（GET /projects，裸数组） */
export function useProjectsList() {
  return useQuery({
    queryKey: queryKeys.projects.list(),
    queryFn: fetchListProjects,
  })
}

/** 单个项目详情（GET /projects/:id）。窗口聚焦不自动重刷，避免打断配置表单编辑。 */
export function useProjectDetail(id: string) {
  return useQuery({
    queryKey: queryKeys.projects.detail(id),
    queryFn: () => fetchGetProject(id),
    enabled: !!id,
    refetchOnWindowFocus: false,
  })
}

/**
 * 每个项目的关联任务数：`GET /scans?project_id=&limit=1&with_total=1`
 * 返回信封里的 total，不受列表分页上限影响。
 */
export function useProjectScanTotals(projectIds: string[]) {
  const results = useQueries({
    queries: projectIds.map((id) => ({
      queryKey: queryKeys.scans.list({
        project_id: id,
        limit: 1,
        with_total: true,
      }),
      queryFn: () =>
        fetchListScansPaged({ project_id: id, limit: 1, with_total: true }),
      staleTime: 30_000,
      enabled: !!id,
    })),
  })

  const totals: Record<string, number> = {}
  results.forEach((result, index) => {
    const id = projectIds[index]
    if (id && result.data) totals[id] = result.data.total ?? 0
  })

  return {
    totals,
    isLoading: results.some((result) => result.isPending),
  }
}

export type ProxyOption = {
  /** egress_policy.proxy_id 取值：''=平台默认，'direct'=直连，其余为代理条目 id */
  value: string
  label: string
}

/**
 * 出站代理选项（平台默认 / 直连 / 代理池中已启用的条目）。
 * 平台默认选项仅在平台确实配置了默认代理时出现。
 */
export function useProxyOptions() {
  const proxiesQuery = useQuery({
    queryKey: queryKeys.proxies.list(),
    queryFn: fetchListProxies,
    staleTime: 60_000,
  })
  const defaultProxyQuery = useQuery({
    queryKey: queryKeys.proxies.default(),
    queryFn: fetchGetDefaultProxy,
    staleTime: 60_000,
  })

  const proxies = proxiesQuery.data?.proxies ?? []
  const defaultProxy = defaultProxyQuery.data
  const options: ProxyOption[] = []
  if (defaultProxy?.url) {
    options.push({
      value: PLATFORM_DEFAULT_PROXY_VALUE,
      label: `平台默认 · ${defaultProxy.name}`,
    })
  }
  options.push({ value: 'direct', label: '直连' })
  for (const proxy of proxies) {
    if (!proxy.enabled) continue
    options.push({ value: proxy.id, label: `${proxy.name} · ${proxy.url}` })
  }

  return {
    options,
    defaultProxy,
    isLoading: proxiesQuery.isPending || defaultProxyQuery.isPending,
  }
}
