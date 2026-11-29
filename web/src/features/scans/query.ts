import { useQueries, useQuery } from '@tanstack/react-query'
import {
  fetchGetCapabilities,
  fetchGetScan,
  fetchListProjects,
  fetchListScansPaged,
  fetchListStrategies,
  fetchScanDiff,
  fetchScanSummary,
  fetchScanTargets,
  queryKeys,
} from '@/api'
import { isScanActive } from './utils'

/** 列表轮询间隔：有活跃任务时才刷新 */
const LIST_POLL_MS = 9_000
/** 详情轮询间隔 */
const DETAIL_POLL_MS = 5_000

/** 任务列表（服务端分页 + with_total）；有活跃任务且开启自动刷新时轮询 */
export function useScansList(
  params: Api.Scan.ListScansParams,
  pollEnabled = true
) {
  return useQuery({
    queryKey: queryKeys.scans.list(params),
    queryFn: () => fetchListScansPaged(params),
    refetchInterval: (query) => {
      if (!pollEnabled) return false
      const items = query.state.data?.items ?? []
      return items.some((scan) => isScanActive(scan.status))
        ? LIST_POLL_MS
        : false
    },
  })
}

const COUNT_STATUSES = ['running', 'pending', 'completed', 'failed'] as const
export type ScanStatusCounts = Record<
  'all' | (typeof COUNT_STATUSES)[number],
  number
>

/**
 * 各状态的任务总数：每个状态一个 `limit=1&with_total=1` 小请求，
 * 不受列表分页或搜索条件影响。
 */
export function useScanStatusCounts(projectId?: string) {
  const results = useQueries({
    queries: [
      {
        queryKey: queryKeys.scans.list({
          project_id: projectId,
          limit: 1,
          with_total: true,
          counts: 'all',
        }),
        queryFn: () =>
          fetchListScansPaged({
            project_id: projectId,
            limit: 1,
            offset: 0,
            with_total: true,
          }),
        staleTime: 15_000,
      },
      ...COUNT_STATUSES.map((status) => ({
        queryKey: queryKeys.scans.list({
          project_id: projectId,
          status,
          limit: 1,
          with_total: true,
          counts: status,
        }),
        queryFn: () =>
          fetchListScansPaged({
            project_id: projectId,
            status,
            limit: 1,
            offset: 0,
            with_total: true,
          }),
        staleTime: 15_000,
      })),
    ],
  })

  const counts: ScanStatusCounts = {
    all: results[0]?.data?.total ?? 0,
    running: results[1]?.data?.total ?? 0,
    pending: results[2]?.data?.total ?? 0,
    completed: results[3]?.data?.total ?? 0,
    failed: results[4]?.data?.total ?? 0,
  }

  return {
    counts,
    isLoading: results.some((result) => result.isPending),
  }
}

/** 项目下拉选项（GET /projects 裸数组） */
export function useProjectOptions() {
  return useQuery({
    queryKey: queryKeys.projects.list(),
    queryFn: fetchListProjects,
    staleTime: 60_000,
  })
}

/** 发现策略目录（GET /strategies） */
export function useStrategies() {
  return useQuery({
    queryKey: queryKeys.meta.strategies(),
    queryFn: fetchListStrategies,
    staleTime: 5 * 60_000,
  })
}

/** 后端能力（nuclei 模板、代理等），用于真实可用性提示 */
export function useBackendCapabilities() {
  return useQuery({
    queryKey: queryKeys.meta.capabilities(),
    queryFn: fetchGetCapabilities,
    staleTime: 60_000,
  })
}

/** 单个任务详情 */
export function useScanDetail(scanId: string) {
  return useQuery({
    queryKey: queryKeys.scans.detail(scanId),
    queryFn: () => fetchGetScan(scanId),
    enabled: !!scanId,
    refetchInterval: (query) =>
      isScanActive(query.state.data?.status) ? DETAIL_POLL_MS : false,
  })
}

/** 任务按类型的资产计数 + 聚合进度；`active` 时随详情一起轮询 */
export function useScanSummary(scanId: string, active = false) {
  return useQuery({
    queryKey: queryKeys.scans.summary(scanId),
    queryFn: () => fetchScanSummary(scanId),
    enabled: !!scanId,
    refetchInterval: active ? DETAIL_POLL_MS : false,
  })
}

/** 任务原始输入目标 */
export function useScanTargets(scanId: string, enabled = true) {
  return useQuery({
    queryKey: queryKeys.scans.targets(scanId),
    queryFn: () => fetchScanTargets(scanId),
    enabled: !!scanId && enabled,
    staleTime: 60_000,
  })
}

/** 新增资产 Diff（按需加载） */
export function useScanDiff(scanId: string, enabled: boolean) {
  return useQuery({
    queryKey: queryKeys.scans.diff(scanId),
    queryFn: () => fetchScanDiff(scanId),
    enabled: !!scanId && enabled,
  })
}
