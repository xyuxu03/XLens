import { useQuery } from '@tanstack/react-query'
import {
  fetchListAssetsPaged,
  fetchListPolicies,
  fetchListProjects,
  fetchListSchedules,
  fetchScheduleChanges,
  queryKeys,
} from '@/api'
import { useStrategies } from '@/features/scans/query'

/** 调度列表（GET /schedules 裸数组） */
export function useSchedules(projectId?: string) {
  return useQuery({
    queryKey: queryKeys.schedules.list({ project_id: projectId }),
    queryFn: () => fetchListSchedules({ project_id: projectId }),
    staleTime: 15_000,
  })
}

export function useScheduleProjects() {
  return useQuery({
    queryKey: queryKeys.projects.list(),
    queryFn: fetchListProjects,
    staleTime: 60_000,
  })
}

export function useScheduleStrategies() {
  return useStrategies()
}

export function useSchedulePresets() {
  return useQuery({
    queryKey: queryKeys.meta.policyPresets(),
    queryFn: fetchListPolicies,
    staleTime: 5 * 60_000,
  })
}

/** 监控变更：两次最新完成运行的资产 diff */
export function useScheduleChanges(ref: string | undefined) {
  return useQuery({
    queryKey: queryKeys.schedules.changes(ref ?? ''),
    queryFn: () => fetchScheduleChanges(ref!),
    enabled: Boolean(ref),
  })
}

/** 近期新增资产（监控 Drawer） */
export function useMonitorAssets(
  since: string,
  page: number,
  pageSize: number
) {
  return useQuery({
    queryKey: queryKeys.assets.list({
      since,
      limit: pageSize,
      offset: page * pageSize,
    }),
    queryFn: () =>
      fetchListAssetsPaged({
        since,
        limit: pageSize,
        offset: page * pageSize,
      }),
    placeholderData: (previous) => previous,
  })
}
