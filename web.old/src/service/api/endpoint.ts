import { request } from '../request';

/** list endpoints / APIs (GET /endpoints) — bare array */
export function fetchListEndpoints(params?: Api.Endpoint.EndpointQuery) {
  return request<Api.Endpoint.Endpoint[]>({ url: '/endpoints', params });
}

/** list endpoints with the total envelope (with_total=1) — server-driven UI paging */
export function fetchListEndpointsPaged(params?: Api.Endpoint.EndpointQuery) {
  return request<Api.Endpoint.EndpointsPage>({ url: '/endpoints', params: { ...params, with_total: 1 } });
}
