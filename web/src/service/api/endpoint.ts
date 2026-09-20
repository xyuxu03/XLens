import { request } from '../request';

/** list endpoints / APIs (GET /endpoints) — bare array */
export function fetchListEndpoints(params?: Api.Endpoint.EndpointQuery) {
  return request<Api.Endpoint.Endpoint[]>({ url: '/endpoints', params });
}
