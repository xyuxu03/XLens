import { request, type RequestOptions } from './http'

/** Proxy pool (all authenticated roles can read; writes are admin-only). */
export function fetchListProxies(options?: RequestOptions) {
  return request<Api.Proxy.ProxiesResponse>({
    url: '/proxies',
    signal: options?.signal,
  })
}

/** Platform default proxy (empty id = none). */
export function fetchGetDefaultProxy(options?: RequestOptions) {
  return request<Api.Proxy.DefaultProxy>({
    url: '/settings/proxy-default',
    signal: options?.signal,
  })
}

/** Set the platform default; pass '' to clear it. */
export function fetchSetDefaultProxy(id: string) {
  return request<Api.Proxy.DefaultProxy>({
    url: '/settings/proxy-default',
    method: 'put',
    data: { id },
  })
}

export function fetchCreateProxy(data: Api.Proxy.CreateProxy) {
  return request<Api.Proxy.ProxyItem>({
    url: '/proxies',
    method: 'post',
    data,
  })
}

export function fetchUpdateProxy(id: string, data: Api.Proxy.CreateProxy) {
  return request<Api.Proxy.ProxyItem>({
    url: `/proxies/${id}`,
    method: 'put',
    data,
  })
}

/** Rejected by the backend while a project still references this entry. */
export function fetchDeleteProxy(id: string) {
  return request<null>({ url: `/proxies/${id}`, method: 'delete' })
}
