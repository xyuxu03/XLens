import { request, type RequestOptions } from './http'

/** Paged assets (`with_total=1`) for server-driven UI paging. */
export function fetchListAssetsPaged(
  params?: Api.Asset.AssetQuery,
  options?: RequestOptions
) {
  return request<Api.Asset.AssetsPage>({
    url: '/assets',
    params: { ...params, with_total: 1 },
    signal: options?.signal,
  })
}

export function fetchGetAssetGraph(id: string, options?: RequestOptions) {
  return request<Api.Asset.AssetGraph>({
    url: `/assets/${id}/graph`,
    signal: options?.signal,
  })
}

export function fetchAssetTypeCountsFiltered(
  params: {
    project_id?: string
    scan_id?: string
    source?: string
    include_suppressed?: '1'
  },
  options?: RequestOptions
) {
  return request<Record<string, number>>({
    url: '/assets/counts',
    params,
    signal: options?.signal,
  })
}

export function fetchUpdateAssetTags(
  id: string,
  add: string[],
  remove: string[]
) {
  return request<Api.Asset.Asset>({
    url: '/assets/tags',
    method: 'post',
    data: { id, add, remove },
  })
}

export function fetchBulkDeleteAssets(ids: string[]) {
  return request<{ deleted: number }>({
    url: '/assets/bulk-delete',
    method: 'post',
    data: { ids },
  })
}
