import { request } from './http'

export function fetchScanRuntimeConfig() {
  return request<Api.System.RuntimeConfig>({ url: '/settings/scan' })
}

export function fetchUpdateScanRuntimeConfig(data: Api.System.RuntimeConfig) {
  return request<Api.System.RuntimeConfig>({
    url: '/settings/scan',
    method: 'put',
    data,
  })
}

/** Real parameters behind each built-in speed preset (read-only). */
export function fetchPolicyPresets() {
  return request<Api.System.PresetList>({ url: '/policies/presets' })
}

export function fetchHTTPAuthSettings() {
  return request<Api.System.HTTPAuthSettings>({
    url: '/settings/http-auth',
  })
}

export function updateHTTPAuthSettings(enabled: boolean) {
  return request<Api.System.HTTPAuthSettings>({
    url: '/settings/http-auth',
    method: 'put',
    data: { enabled },
  })
}

export function fetchSystemHealth() {
  return request<Api.System.Health>({ url: '/system/health' })
}
