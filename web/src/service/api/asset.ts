import { request } from '../request';

/** list assets (GET /assets?project_id&type&search&tag&scan_id&limit&offset) — bare array */
export function fetchListAssets(params?: Api.Asset.AssetQuery) {
  return request<Api.Asset.Asset[]>({ url: '/assets', params });
}

/** list assets with the total envelope (with_total=1) — server-driven UI paging */
export function fetchListAssetsPaged(params?: Api.Asset.AssetQuery) {
  return request<Api.Asset.AssetsPage>({ url: '/assets', params: { ...params, with_total: 1 } });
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
