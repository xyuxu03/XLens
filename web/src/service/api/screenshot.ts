import { request } from '../request';

export interface ScreenshotResult {
  asset_id: string;
  url: string;
  created_at: string;
}

export function fetchCaptureScreenshot(projectId: string, assetId: string, fullPage = false) {
  return request<ScreenshotResult>({
    url: '/screenshots',
    method: 'post',
    data: { project_id: projectId, asset_id: assetId, full_page: fullPage }
  });
}

export function fetchAssetScreenshot(assetId: string) {
  return request<Blob, 'blob'>({
    url: `/screenshots/asset/${encodeURIComponent(assetId)}`,
    responseType: 'blob'
  });
}
