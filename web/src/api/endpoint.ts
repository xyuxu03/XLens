import { request } from './http'

/** List endpoints / APIs (GET /endpoints) — bare array. */
export function fetchListEndpoints(params?: Api.Endpoint.EndpointQuery) {
  return request<Api.Endpoint.Endpoint[]>({ url: '/endpoints', params })
}

/** Paged endpoints (`with_total=1`) for server-driven UI paging. */
export function fetchListEndpointsPaged(params?: Api.Endpoint.EndpointQuery) {
  return request<Api.Endpoint.EndpointsPage>({
    url: '/endpoints',
    params: { ...params, with_total: 1 },
  })
}

export function fetchGetEndpoint(id: string) {
  return request<Api.Endpoint.Endpoint>({ url: `/endpoints/${id}` })
}

/** Fetch every matching endpoint in bounded pages (CSV export). */
export async function fetchAllEndpoints(
  params?: Api.Endpoint.EndpointQuery
): Promise<Api.Endpoint.Endpoint[]> {
  const items: Api.Endpoint.Endpoint[] = []
  const limit = 1000
  let offset = 0

  for (;;) {
    const page = await fetchListEndpointsPaged({ ...params, limit, offset })
    items.push(...page.items)
    if (!page.items.length || page.items.length < limit) return items
    if (typeof page.total === 'number' && items.length >= page.total)
      return items
    offset += page.items.length
  }
}

/** Crawled URLs (GET /urls). */
export function fetchListURLs(params?: {
  project_id?: string
  limit?: number
}) {
  return request<Api.Asset.Asset[]>({ url: '/urls', params })
}

/** Authoritative API inventory (openapi / graphql sources). */
export function fetchListAPIs(params?: {
  project_id?: string
  limit?: number
}) {
  return request<Api.Endpoint.Endpoint[]>({ url: '/apis', params })
}

/** Endpoints belonging to one webapp origin. */
export function fetchWebAppAPIs(params: {
  project_id?: string
  origin: string
  limit?: number
}) {
  return request<Api.Endpoint.Endpoint[]>({
    url: '/webapp-apis',
    params,
  })
}
