import { request } from '../request';

/** 全局代理当前生效值与来源 */
export function fetchGetProxySettings() {
  return request<Api.Settings.ProxySetting>({ url: '/settings/proxy' });
}

/** 保存全局代理覆盖；空串 = 显式直连（覆盖 yaml 中的代理） */
export function fetchSetProxySettings(url: string) {
  return request<Api.Settings.ProxySetting>({ url: '/settings/proxy', method: 'put', data: { url } });
}

/** 清除覆盖，回退到 yaml 配置 */
export function fetchClearProxySettings() {
  return request<Api.Settings.ProxySetting>({ url: '/settings/proxy', method: 'delete' });
}
