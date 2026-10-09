import { request } from '../request';

/** 代理池列表（全部登录角色可读：新建项目时选择代理用） */
export function fetchListProxies() {
  return request<Api.Proxy.ProxiesResponse>({ url: '/proxies' });
}

/** 平台默认代理（id 为空 = 未设默认） */
export function fetchGetDefaultProxy() {
  return request<Api.Proxy.DefaultProxy>({ url: '/settings/proxy-default' });
}

/** 设置平台默认代理；id 传空串 = 清除默认 */
export function fetchSetDefaultProxy(id: string) {
  return request<Api.Proxy.DefaultProxy>({ url: '/settings/proxy-default', method: 'put', data: { id } });
}

/** 新增代理 */
export function fetchCreateProxy(data: Api.Proxy.CreateProxy) {
  return request<Api.Proxy.ProxyItem>({ url: '/proxies', method: 'post', data });
}

/** 更新代理 */
export function fetchUpdateProxy(id: string, data: Api.Proxy.CreateProxy) {
  return request<Api.Proxy.ProxyItem>({ url: `/proxies/${id}`, method: 'put', data });
}

/** 删除代理（被项目引用时后端拒绝） */
export function fetchDeleteProxy(id: string) {
  return request<null>({ url: `/proxies/${id}`, method: 'delete' });
}
