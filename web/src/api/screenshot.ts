import { authFetchBlob } from './auth-fetch'
import { apiUrl } from './base-url'
import { request } from './http'

export interface ScreenshotResult {
  asset_id: string
  url: string
  created_at: string
}

export function fetchCaptureScreenshot(
  projectId: string,
  assetId: string,
  fullPage = false
) {
  return request<ScreenshotResult>({
    url: '/screenshots',
    method: 'post',
    data: { project_id: projectId, asset_id: assetId, full_page: fullPage },
  })
}

export function fetchAssetScreenshot(assetId: string) {
  return authFetchBlob(
    apiUrl(`/screenshots/asset/${encodeURIComponent(assetId)}`)
  )
}
