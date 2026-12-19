import {
  useQueries,
  useQuery,
  type PlaceholderDataFunction,
} from '@tanstack/react-query'
import {
  fetchAssetTypeCountsFiltered,
  fetchListAssetsPaged,
  queryKeys,
} from '@/api'
import { projectListOptions } from '@/lib/query/query-options'
import { QUERY_POLICIES, withQueryPolicy } from '@/lib/query/query-policy'
import { ASSET_DIMENSIONS } from './utils'

/**
 * Same list scope? Pagination (`limit`/`offset`) is intentionally ignored so
 * flipping pages keeps the previous rows, while changing project, dimension,
 * search or any filter drops them.
 */
export function sameAssetScope(
  previous?: Api.Asset.AssetQuery,
  next?: Api.Asset.AssetQuery
): boolean {
  if (!previous || !next) return false

  const previousRecord = previous as Record<string, unknown>
  const nextRecord = next as Record<string, unknown>
  const keys = new Set([
    ...Object.keys(previousRecord),
    ...Object.keys(nextRecord),
  ])

  for (const key of keys) {
    if (key === 'limit' || key === 'offset') continue
    if (previousRecord[key] !== nextRecord[key]) return false
  }
  return true
}

/**
 * `placeholderData` that only keeps the previous page when the list scope is
 * unchanged. React Query keys already include params, so a project/dimension
 * switch would otherwise briefly render the previous project's rows.
 */
export function assetListPlaceholderData(
  params: Api.Asset.AssetQuery
): PlaceholderDataFunction<
  Api.Asset.AssetsPage,
  Error,
  Api.Asset.AssetsPage,
  readonly unknown[]
> {
  return (previous, previousQuery) => {
    const previousParams = previousQuery?.queryKey[2] as
      | Api.Asset.AssetQuery
      | undefined
    if (!sameAssetScope(previousParams, params)) return undefined
    return previous
  }
}

/** 资产列表（服务端分页 + with_total） */
export function useAssetList(params: Api.Asset.AssetQuery) {
  return useQuery({
    queryKey: queryKeys.assets.list(params),
    queryFn: ({ signal }) => fetchListAssetsPaged(params, { signal }),
    placeholderData: assetListPlaceholderData(params),
    ...withQueryPolicy(QUERY_POLICIES.assetList),
  })
}

/**
 * 各资产类型计数：维度 Tab 的全局计数。
 *
 * 固定来源维度（WIH）额外请求一次 `source` 计数并写入
 * `dimension:<key>`，避免 Tab 计数与列表结果不一致。
 *
 * 计数 key 只包含项目范围，翻页/筛选不会重刷全局计数；各请求并行。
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
        queryFn: ({ signal }: { signal: AbortSignal }) =>
          fetchAssetTypeCountsFiltered({ project_id: projectId }, { signal }),
        ...withQueryPolicy(QUERY_POLICIES.assetCounts),
      },
      ...sourced.map((dimension) => ({
        queryKey: queryKeys.assets.counts({
          project_id: projectId,
          source: dimension.source,
        }),
        queryFn: ({ signal }: { signal: AbortSignal }) =>
          fetchAssetTypeCountsFiltered(
            {
              project_id: projectId,
              source: dimension.source,
            },
            { signal }
          ),
        ...withQueryPolicy(QUERY_POLICIES.assetCounts),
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

/** 项目下拉（复用项目列表缓存） */
export function useAssetProjects() {
  return useQuery(projectListOptions())
}
