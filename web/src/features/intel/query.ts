import { useQuery } from '@tanstack/react-query'
import {
  fetchCVESearch,
  fetchGitHubSearch,
  fetchGitHubStatus,
  fetchIntelMonitorResults,
  fetchIntelMonitors,
  queryKeys,
} from '@/api'

/** GitHub Token 是否已配置（未配置时搜索返回 503 中文提示）。 */
export function useGitHubStatus() {
  return useQuery({
    queryKey: queryKeys.intel.githubStatus(),
    queryFn: fetchGitHubStatus,
    staleTime: 60_000,
  })
}

/** GitHub 代码泄露搜索：仅在提交关键字后请求。 */
export function useGitHubSearch(q: string) {
  return useQuery({
    queryKey: queryKeys.intel.githubSearch(q),
    queryFn: () => fetchGitHubSearch(q, 100),
    enabled: q.length > 0,
    staleTime: 5 * 60_000,
    retry: false,
  })
}

/** NVD CVE 搜索：仅在提交关键字后请求。 */
export function useCVESearch(q: string) {
  return useQuery({
    queryKey: queryKeys.intel.cveSearch(q),
    queryFn: () => fetchCVESearch(q, 100),
    enabled: q.length > 0,
    staleTime: 5 * 60_000,
    retry: false,
  })
}

/** 定时情报监控列表（GET /intel/monitors 返回 `{items}`）。 */
export function useIntelMonitors() {
  return useQuery({
    queryKey: queryKeys.intel.monitors(),
    queryFn: fetchIntelMonitors,
    staleTime: 15_000,
  })
}

/** 单个监控的命中结果与运行历史。 */
export function useIntelMonitorResults(id?: string) {
  return useQuery({
    queryKey: queryKeys.intel.monitorResults(id ?? ''),
    queryFn: () => fetchIntelMonitorResults(id!),
    enabled: Boolean(id),
    staleTime: 10_000,
  })
}
