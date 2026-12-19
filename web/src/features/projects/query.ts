import { useMemo } from 'react'
import { useQuery } from '@tanstack/react-query'
import {
  fetchGetDefaultProxy,
  fetchGetProject,
  fetchListProxies,
  fetchProjectScanCounts,
  fetchProjectScanCountsLegacy,
  queryKeys,
} from '@/api'
import {
  projectListOptions,
  projectScanCountsOptions,
} from '@/lib/query/query-options'
import { QUERY_POLICIES, withQueryPolicy } from '@/lib/query/query-policy'
import { useConsoleCapabilities } from '@/hooks/use-console-capabilities'
import { PLATFORM_DEFAULT_PROXY_VALUE } from './utils'

/** 项目列表（GET /projects，裸数组） */
export function useProjectsList() {
  return useQuery(projectListOptions())
}

/** 单个项目详情（GET /projects/:id）。窗口聚焦不自动重刷，避免打断配置表单编辑。 */
export function useProjectDetail(id: string) {
  return useQuery({
    queryKey: queryKeys.projects.detail(id),
    queryFn: ({ signal }) => fetchGetProject(id, { signal }),
    enabled: !!id,
    refetchOnWindowFocus: false,
    ...withQueryPolicy(QUERY_POLICIES.projectList),
  })
}

/**
 * 每个项目的关联任务数：一次 `GET /projects/scan-counts` 聚合请求，
 * 不再按项目并发 `useQueries`。返回结构与旧实现兼容（totals/isLoading），
 * 传入 projectIds 时只筛选关心的项目，未返回的项目保持 `undefined`，
 * 页面据此展示占位而不是把缺失统计当成 0。
 */
export function useProjectScanTotals(projectIds?: string[]) {
  const consoleCaps = useConsoleCapabilities()
  const query = useQuery({
    ...projectScanCountsOptions(),
    queryFn: ({ signal }) =>
      consoleCaps.aggregateCounts
        ? fetchProjectScanCounts({ signal })
        : fetchProjectScanCountsLegacy(projectIds, { signal }),
    enabled:
      consoleCaps.resolved &&
      (projectIds === undefined || projectIds.length > 0),
  })

  const totals = useMemo<Record<string, number>>(() => {
    const data = query.data
    if (!data) return {}
    if (!projectIds) return data

    // A successful grouped query omits projects with zero scans; fill those
    // as real zeros. Before success the map stays empty so the UI can show an
    // unavailable placeholder instead of a misleading zero.
    const filtered: Record<string, number> = {}
    for (const id of projectIds) {
      filtered[id] = data[id] ?? 0
    }
    return filtered
  }, [projectIds, query.data])

  return {
    totals,
    isLoading: query.isPending,
    isFetching: query.isFetching,
    isError: query.isError,
    isSuccess: query.isSuccess,
    error: query.error,
    refetch: query.refetch,
  }
}

type ProxyOption = {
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
    queryFn: ({ signal }) => fetchListProxies({ signal }),
    staleTime: 60_000,
    gcTime: QUERY_POLICIES.projectList.gcTime,
  })
  const defaultProxyQuery = useQuery({
    queryKey: queryKeys.proxies.default(),
    queryFn: ({ signal }) => fetchGetDefaultProxy({ signal }),
    staleTime: 60_000,
    gcTime: QUERY_POLICIES.projectList.gcTime,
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
