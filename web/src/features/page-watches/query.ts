import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  fetchCreatePageWatch,
  fetchDeletePageWatch,
  fetchListPageWatches,
  fetchSetPageWatchEnabled,
  fetchUpdatePageWatch,
  fetchWatchDiff,
  fetchWatchLatestContent,
  fetchListWatchObservations,
  fetchWatchObservationContent,
  queryKeys,
} from '@/api'
import { toast } from 'sonner'
import { getErrorMessage } from '@/lib/handle-server-error'

/** watch 列表（服务端分页包络）。空 project_id 后端会 422，前端不发起。 */
export function usePageWatches(params: Api.PageWatch.WatchListParams) {
  return useQuery({
    queryKey: queryKeys.pageWatches.list(params),
    queryFn: () => fetchListPageWatches({ ...params, with_total: true }),
    placeholderData: (previous) => previous,
    enabled: Boolean(params.project_id?.trim()),
  })
}

/** 观测历史元数据（viewer 可见；不含正文） */
export function useWatchObservations(
  watchId: string | undefined,
  projectId?: string
) {
  return useQuery({
    queryKey: queryKeys.pageWatches.observations(watchId ?? '', { projectId }),
    queryFn: () =>
      fetchListWatchObservations(watchId ?? '', {
        project_id: projectId ?? '',
        limit: 50,
      }),
    enabled: Boolean(watchId && projectId?.trim()),
  })
}

export function usePageWatchMutations() {
  const queryClient = useQueryClient()
  const refresh = () =>
    queryClient.invalidateQueries({ queryKey: queryKeys.pageWatches.all })

  const create = useMutation({
    mutationFn: fetchCreatePageWatch,
    onSuccess: async () => {
      toast.success('监控已创建')
      await refresh()
    },
    onError: (error) => toast.error(getErrorMessage(error, '创建监控失败')),
  })

  const update = useMutation({
    mutationFn: ({
      id,
      projectId,
      data,
    }: {
      id: string
      projectId: string
      data: Api.PageWatch.UpdateWatchRequest
    }) => fetchUpdatePageWatch(id, projectId, data),
    onSuccess: async () => {
      toast.success('监控已更新')
      await refresh()
    },
    onError: (error) => toast.error(getErrorMessage(error, '更新监控失败')),
  })

  const remove = useMutation({
    mutationFn: ({ id, projectId }: { id: string; projectId: string }) =>
      fetchDeletePageWatch(id, projectId),
    onSuccess: async () => {
      toast.success('监控已删除')
      await refresh()
    },
    onError: (error) => toast.error(getErrorMessage(error, '删除监控失败')),
  })

  const toggle = useMutation({
    mutationFn: ({
      id,
      projectId,
      enabled,
    }: {
      id: string
      projectId: string
      enabled: boolean
    }) => fetchSetPageWatchEnabled(id, projectId, enabled),
    onSuccess: async (_watch, variables) => {
      toast.success(variables.enabled ? '监控已启用' : '监控已停用')
      await refresh()
    },
    onError: (error) => toast.error(getErrorMessage(error, '切换监控失败')),
  })

  return { create, update, remove, toggle }
}

/**
 * 原始正文（最新）：只有页面确认 canViewBody（admin/system_admin）时才
 * 调用 —— viewer 下后端 403，前端也从不出示正文入口。
 */
export function useWatchLatestBody(
  watchId: string | undefined,
  projectId?: string,
  enabled?: boolean
) {
  return useQuery({
    queryKey: [
      ...queryKeys.pageWatches.detail(watchId ?? ''),
      'latest-body',
      projectId ?? '',
    ],
    queryFn: () => fetchWatchLatestContent(watchId!, projectId ?? ''),
    enabled: (enabled ?? true) && Boolean(watchId && projectId?.trim()),
  })
}

/** 单条观测正文（admin）；启用位由调用方以 canViewBody 控制 */
export function useObservationBody(
  watchId: string | undefined,
  observationId: number | null,
  projectId?: string,
  enabled?: boolean
) {
  return useQuery({
    queryKey: [
      ...queryKeys.pageWatches.observations(watchId ?? '', {
        projectId,
        bodyOf: observationId,
      }),
    ],
    queryFn: () =>
      fetchWatchObservationContent(
        watchId ?? '',
        observationId ?? 0,
        projectId ?? ''
      ),
    enabled:
      (enabled ?? true) &&
      Boolean(watchId && projectId?.trim()) &&
      observationId !== null,
  })
}

/** 两观测之间的有界 diff（admin） */
export function useWatchDiff(
  watchId: string | undefined,
  projectId?: string,
  from?: number | null,
  to?: number | null,
  enabled?: boolean
) {
  return useQuery({
    queryKey: [
      ...queryKeys.pageWatches.detail(watchId ?? ''),
      'diff',
      projectId ?? '',
      from ?? null,
      to ?? null,
    ],
    queryFn: () =>
      fetchWatchDiff(watchId!, {
        project_id: projectId ?? '',
        ...(from !== null && from !== undefined ? { from } : {}),
        ...(to !== null && to !== undefined ? { to } : {}),
      }),
    enabled: (enabled ?? true) && Boolean(watchId && projectId?.trim()),
  })
}
