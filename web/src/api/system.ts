import { request, type RequestOptions } from './http'

export function fetchScanRuntimeConfig(options?: RequestOptions) {
  return request<Api.System.RuntimeConfig>({
    url: '/settings/scan',
    signal: options?.signal,
  })
}

export function fetchUpdateScanRuntimeConfig(data: Api.System.RuntimeConfig) {
  return request<Api.System.RuntimeConfig>({
    url: '/settings/scan',
    method: 'put',
    data,
  })
}

/** Real parameters behind each built-in speed preset (read-only). */
export function fetchPolicyPresets(options?: RequestOptions) {
  return request<Api.System.PresetList>({
    url: '/policies/presets',
    signal: options?.signal,
  })
}

export function fetchHTTPAuthSettings(options?: RequestOptions) {
  return request<Api.System.HTTPAuthSettings>({
    url: '/settings/http-auth',
    signal: options?.signal,
  })
}

export function updateHTTPAuthSettings(enabled: boolean) {
  return request<Api.System.HTTPAuthSettings>({
    url: '/settings/http-auth',
    method: 'put',
    data: { enabled },
  })
}

export function fetchWorkerSettings(options?: RequestOptions) {
  return request<Api.System.WorkerSettings>({
    url: '/settings/workers',
    signal: options?.signal,
  })
}

export function updateWorkerSettings(data: Api.System.WorkerSettingsUpdate) {
  return request<Api.System.WorkerSettings>({
    url: '/settings/workers',
    method: 'put',
    data,
  })
}

export function fetchSystemHealth(options?: RequestOptions) {
  return request<Api.System.Health>({
    url: '/system/health',
    signal: options?.signal,
  })
}
