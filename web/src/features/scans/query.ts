import { useQuery } from '@tanstack/react-query'
import {
  fetchGetCapabilities,
  fetchGetScanSummary,
  fetchListStrategies,
  fetchScanDiff,
  fetchScanStatusCounts,
  fetchScanStatusCountsLegacy,
  fetchScanSummary,
  fetchScanTargets,
  queryKeys,
} from '@/api'
import {
  projectListOptions,
  scanListOptions,
  scanStatusCountsOptions,
} from '@/lib/query/query-options'
import { QUERY_POLICIES, withQueryPolicy } from '@/lib/query/query-policy'
import { useConsoleCapabilities } from '@/hooks/use-console-capabilities'
import { isScanActive } from './utils'

/** 列表轮询间隔：有活跃任务时才刷新 */
const LIST_POLL_MS = QUERY_POLICIES.activeScanList.refetchInterval
/** 详情轮询间隔 */
const DETAIL_POLL_MS = QUERY_POLICIES.activeScanDetail.refetchInterval

const LIST_IDLE_POLL_MS = 45_000
const LIVE_SPARSE_POLL_MS = 60_000

/**
 * 任务列表（服务端分页 + with_total）。轮询策略：
 * - SSE live 时关闭高频轮询，仅保留 60s 稀疏一致性检查；
 * - SSE 降级/禁用时：有活跃任务 9s，无活跃任务 45s（仍能看到他人新建任务）；
 * - 用户关闭自动刷新或页面隐藏时停止轮询。
 */
export function useScansList(
  params: Api.Scan.ListScansParams,
  pollEnabled = true,
  options: { live?: boolean; enabled?: boolean } = {}
) {
  const live = options.live ?? false
  return useQuery({
    ...scanListOptions(params),
    enabled: options.enabled ?? true,
    refetchInterval: (query) => {
      if (!pollEnabled) return false
      if (live) return LIVE_SPARSE_POLL_MS
      const items = query.state.data?.items ?? []
      return items.some((scan) => isScanActive(scan.status))
        ? LIST_POLL_MS
        : LIST_IDLE_POLL_MS
    },
  })
}

export type ScanStatusCounts = Record<
  'all' | 'running' | 'pending' | 'completed' | 'failed',
  number
> & {
  pausing?: number
  paused?: number
  cancelling?: number
  cancelled?: number
  [status: string]: number | undefined
}

/**
 * 各状态的任务总数：单次 `GET /scans/status-counts?project_id=`。
 *
 * `all` 由后端统计全部有效任务（含 paused/cancelled 等状态），
 * 缺失字段补 0；活跃任务存在时按 15s 轮询。
 */
export function useScanStatusCounts(
  projectId?: string,
  pollEnabled = true,
  options: { live?: boolean; enabled?: boolean } = {}
) {
  const live = options.live ?? false
  const consoleCaps = useConsoleCapabilities()
  const query = useQuery({
    ...scanStatusCountsOptions(projectId),
    queryFn: ({ signal }) =>
      consoleCaps.aggregateCounts
        ? fetchScanStatusCounts(projectId, { signal })
        : fetchScanStatusCountsLegacy(projectId, { signal }),
    enabled: consoleCaps.resolved && (options.enabled ?? true),
    refetchInterval: (current) => {
      if (!pollEnabled) return false
      const data = current.state.data
      if (!data) return false
      // pausing/cancelling are active transitions too: keep the counters
      // fresh until the scheduler settles them.
      const active =
        (data.running ?? 0) +
        (data.pending ?? 0) +
        (data.pausing ?? 0) +
        (data.cancelling ?? 0)
      if (active <= 0) return false
      return live
        ? LIVE_SPARSE_POLL_MS
        : QUERY_POLICIES.scanStatusCounts.staleTime
    },
  })

  const data = query.data
  const counts: ScanStatusCounts = {
    ...(data ?? {}),
    all: data?.all ?? 0,
    running: data?.running ?? 0,
    pending: data?.pending ?? 0,
    completed: data?.completed ?? 0,
    failed: data?.failed ?? 0,
    pausing: data?.pausing ?? 0,
    cancelling: data?.cancelling ?? 0,
    paused: data?.paused ?? 0,
    cancelled: data?.cancelled ?? 0,
  }

  return {
    counts,
    isLoading: query.isPending,
    isFetching: query.isFetching,
    isError: query.isError,
    isSuccess: query.isSuccess,
    error: query.error,
    refetch: query.refetch,
  }
}

/** 项目下拉选项（GET /projects 裸数组，复用项目列表缓存） */
export function useProjectOptions() {
  return useQuery(projectListOptions())
}

/** 发现策略目录（GET /strategies） */
export function useStrategies() {
  return useQuery({
    queryKey: queryKeys.meta.strategies(),
    queryFn: ({ signal }) => fetchListStrategies({ signal }),
    ...withQueryPolicy(QUERY_POLICIES.strategyCatalog),
  })
}

/** 后端能力（漏洞模板、代理等），用于真实可用性提示 */
export function useBackendCapabilities() {
  return useQuery({
    queryKey: queryKeys.meta.capabilities(),
    queryFn: ({ signal }) => fetchGetCapabilities({ signal }),
    ...withQueryPolicy(QUERY_POLICIES.capabilities),
  })
}

const PAUSED_POLL_MS = 30_000

/** 单个任务详情：活跃 5s / 暂停 30s 轮询；SSE live 时只做 60s 稀疏核对；终态停止。 */
export function useScanDetail(
  scanId: string,
  options: { pollEnabled?: boolean; live?: boolean; enabled?: boolean } = {}
) {
  const { pollEnabled = true, live = false, enabled = true } = options
  return useQuery({
    queryKey: queryKeys.scans.detail(scanId),
    queryFn: async ({ signal }): Promise<Api.Scan.ScanDetail> => {
      const summary = await fetchGetScanSummary(scanId, { signal })
      return {
        ...summary.scan,
        stages: summary.stages,
        target_count: summary.target_count,
        target_preview: summary.target_preview,
        allowed_actions: summary.allowed_actions,
      }
    },
    enabled: !!scanId && enabled,
    ...withQueryPolicy(QUERY_POLICIES.completedScanDetail),
    staleTime: (query) =>
      isScanActive(query.state.data?.status)
        ? QUERY_POLICIES.activeScanDetail.staleTime
        : QUERY_POLICIES.completedScanDetail.staleTime,
    refetchInterval: (query) => {
      if (!pollEnabled) return false
      const status = query.state.data?.status
      if (isScanActive(status)) {
        return live ? LIVE_SPARSE_POLL_MS : DETAIL_POLL_MS
      }
      if (status === 'paused') {
        return live ? LIVE_SPARSE_POLL_MS : PAUSED_POLL_MS
      }
      return false
    },
  })
}

/** 任务按类型的资产计数 + 聚合进度；活跃/暂停时随详情策略轮询，终态停止。 */
export function useScanSummary(
  scanId: string,
  active = false,
  options: {
    pollEnabled?: boolean
    live?: boolean
    paused?: boolean
    enabled?: boolean
  } = {}
) {
  const {
    pollEnabled = true,
    live = false,
    paused = false,
    enabled = true,
  } = options
  return useQuery({
    queryKey: queryKeys.scans.summary(scanId),
    queryFn: ({ signal }) => fetchScanSummary(scanId, { signal }),
    enabled: !!scanId && enabled,
    ...withQueryPolicy(
      active
        ? QUERY_POLICIES.activeScanDetail
        : QUERY_POLICIES.completedScanDetail
    ),
    refetchInterval: () => {
      if (!pollEnabled) return false
      if (active) return live ? LIVE_SPARSE_POLL_MS : DETAIL_POLL_MS
      if (paused) return live ? LIVE_SPARSE_POLL_MS : PAUSED_POLL_MS
      return false
    },
  })
}

/** 任务原始输入目标 */
export function useScanTargets(scanId: string, enabled = true) {
  return useQuery({
    queryKey: queryKeys.scans.targets(scanId),
    queryFn: ({ signal }) => fetchScanTargets(scanId, 200, 0, { signal }),
    enabled: !!scanId && enabled,
    ...withQueryPolicy(QUERY_POLICIES.completedScanDetail),
  })
}

/** 新增资产 Diff（按需加载） */
export function useScanDiff(scanId: string, enabled: boolean) {
  return useQuery({
    queryKey: queryKeys.scans.diff(scanId),
    queryFn: ({ signal }) => fetchScanDiff(scanId, { signal }),
    enabled: !!scanId && enabled,
    ...withQueryPolicy(QUERY_POLICIES.completedScanDetail),
  })
}
