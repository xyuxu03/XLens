import { request } from './http'

/** List assets (GET /assets) — bare array. */
export function fetchListAssets(params?: Api.Asset.AssetQuery) {
  return request<Api.Asset.Asset[]>({ url: '/assets', params })
}

/** Paged assets (`with_total=1`) for server-driven UI paging. */
export function fetchListAssetsPaged(params?: Api.Asset.AssetQuery) {
  return request<Api.Asset.AssetsPage>({
    url: '/assets',
    params: { ...params, with_total: 1 },
  })
}

/**
 * Fetch every matching asset in bounded backend pages. Throws on the first
 * failed page instead of returning partial data for an export.
 */
export async function fetchAllAssets(params?: Api.Asset.AssetQuery) {
  const assets: Api.Asset.Asset[] = []
  const limit = 1000
  let offset = 0

  for (;;) {
    const page = await fetchListAssetsPaged({ ...params, limit, offset })
    assets.push(...page.items)

    if (!page.items.length || page.items.length < limit) return assets
    if (typeof page.total === 'number' && assets.length >= page.total)
      return assets

    offset += page.items.length
  }
}

export function fetchGetAsset(id: string) {
  return request<Api.Asset.Asset>({ url: `/assets/${id}` })
}

export function fetchGetAssetGraph(id: string) {
  return request<Api.Asset.AssetGraph>({ url: `/assets/${id}/graph` })
}

export function fetchAssetTypeCounts(projectId?: string) {
  return request<Record<string, number>>({
    url: '/assets/counts',
    params: { project_id: projectId },
  })
}

export function fetchAssetTypeCountsFiltered(params: {
  project_id?: string
  scan_id?: string
  source?: string
  include_suppressed?: '1'
}) {
  return request<Record<string, number>>({ url: '/assets/counts', params })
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
