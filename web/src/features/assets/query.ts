import { useQueries, useQuery } from '@tanstack/react-query'
import {
  fetchAssetTypeCountsFiltered,
  fetchListAssetsPaged,
  fetchListProjects,
  queryKeys,
} from '@/api'
import { ASSET_DIMENSIONS } from './utils'

/** 资产列表（服务端分页 + with_total） */
export function useAssetList(params: Api.Asset.AssetQuery) {
  return useQuery({
    queryKey: queryKeys.assets.list(params),
    queryFn: () => fetchListAssetsPaged(params),
    placeholderData: (previous) => previous,
  })
}

/**
 * 各资产类型计数：维度 Tab 的全局计数。
 *
 * 固定来源维度（WIH）额外请求一次 `source` 计数并写入
 * `dimension:<key>`，避免 Tab 计数与列表结果不一致。
 */
export function useAssetTypeCounts(projectId?: string) {
  const sourced = ASSET_DIMENSIONS.filter((dimension) => dimension.source)
  const results = useQueries({
    queries: [
      {
        queryKey: queryKeys.assets.counts({
          project_id: projectId,
          source: null,
        }),
        queryFn: () => fetchAssetTypeCountsFiltered({ project_id: projectId }),
        staleTime: 30_000,
      },
      ...sourced.map((dimension) => ({
        queryKey: queryKeys.assets.counts({
          project_id: projectId,
          source: dimension.source,
        }),
        queryFn: () =>
          fetchAssetTypeCountsFiltered({
            project_id: projectId,
            source: dimension.source,
          }),
        staleTime: 30_000,
      })),
    ],
  })

  const data: Record<string, number> = { ...(results[0]?.data ?? {}) }
  sourced.forEach((dimension, index) => {
    const scoped = results[index + 1]?.data ?? {}
    data[`dimension:${dimension.key}`] = dimension.types.reduce(
      (sum, type) => sum + (scoped[type] ?? 0),
      0
    )
  })

  return {
    data,
    isLoading: results.some((result) => result.isPending),
  }
}

/** 项目下拉 */
export function useAssetProjects() {
  return useQuery({
    queryKey: queryKeys.projects.list(),
    queryFn: fetchListProjects,
    staleTime: 60_000,
  })
}
