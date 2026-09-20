import { request } from '../request';

/** list assets (GET /assets?project_id&type&search&tag&scan_id&limit&offset) — bare array */
export function fetchListAssets(params?: Api.Asset.AssetQuery) {
  return request<Api.Asset.Asset[]>({ url: '/assets', params });
}

/** get asset (GET /assets/:id) */
export function fetchGetAsset(id: string) {
  return request<Api.Asset.Asset>({ url: `/assets/${id}` });
}

/** get asset graph: node + edges + peers (GET /assets/:id/graph) */
export function fetchGetAssetGraph(id: string) {
  return request<Api.Asset.AssetGraph>({ url: `/assets/${id}/graph` });
}
