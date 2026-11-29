import { request } from '../request';

export function fetchScanRuntimeConfig() {
  return request<Api.System.RuntimeConfig>({ url: '/settings/scan' });
}

export function fetchUpdateScanRuntimeConfig(data: Api.System.RuntimeConfig) {
  return request<Api.System.RuntimeConfig>({ url: '/settings/scan', method: 'put', data });
}

/** 内置速度档位的真实参数（只读，用于在设置页直接展示差异）。 */
export function fetchPolicyPresets() {
  return request<Api.System.PresetList>({ url: '/policies/presets' });
}

export function fetchSystemHealth() {
  return request<Api.System.Health>({ url: '/system/health' });
}

export function fetchSystemVersion() {
  return request<Api.System.Version>({ url: '/system/version' });
}
