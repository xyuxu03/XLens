import { request } from '../request';

/** list assets (GET /assets?project_id&type&search&tag&scan_id&limit&offset) — bare array */
export function fetchListAssets(params?: Api.Asset.AssetQuery) {
  return request<Api.Asset.Asset[]>({ url: '/assets', params });
}

/** list assets with the total envelope (with_total=1) — server-driven UI paging */
export function fetchListAssetsPaged(params?: Api.Asset.AssetQuery) {
  return request<Api.Asset.AssetsPage>({ url: '/assets', params: { ...params, with_total: 1 } });
}

/** Fetch every matching asset in bounded backend pages for complete exports. */
export async function fetchAllAssets(params?: Api.Asset.AssetQuery) {
  const assets: Api.Asset.Asset[] = [];
  const limit = 1000;
  let offset = 0;

  while (true) {
    const { data, error } = await fetchListAssetsPaged({ ...params, limit, offset });
    if (error || !data) return { data: null, error: error ?? new Error('empty asset page') };
    assets.push(...data.items);
    if (!data.items.length || data.items.length < limit || assets.length >= data.total) {
      return { data: assets, error: null };
    }
    offset += data.items.length;
  }
}

/** get asset (GET /assets/:id) */
export function fetchGetAsset(id: string) {
  return request<Api.Asset.Asset>({ url: `/assets/${id}` });
}

/** get asset graph: node + edges + peers (GET /assets/:id/graph) */
export function fetchGetAssetGraph(id: string) {
  return request<Api.Asset.AssetGraph>({ url: `/assets/${id}/graph` });
}

/** per-type asset counts (GET /assets/counts) — the overview type cards */
export function fetchAssetTypeCounts(projectId?: string) {
  return request<Record<string, number>>({ url: '/assets/counts', params: { project_id: projectId } });
}

export function fetchAssetTypeCountsFiltered(params: { project_id?: string; scan_id?: string; source?: string; include_suppressed?: '1' }) {
  return request<Record<string, number>>({ url: '/assets/counts', params });
}

/** update asset tags (POST /assets/tags) — 结果治理：待测试/入口/自定义标签 */
export function fetchUpdateAssetTags(id: string, add: string[], remove: string[]) {
  return request<Api.Asset.Asset>({ url: '/assets/tags', method: 'post', data: { id, add, remove } });
}

/** bulk delete selected assets (POST /assets/bulk-delete) */
export function fetchBulkDeleteAssets(ids: string[]) {
  return request<{ deleted: number }>({ url: '/assets/bulk-delete', method: 'post', data: { ids } });
}
