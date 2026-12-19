import { request, type RequestOptions } from './http'

/** Paged endpoints (`with_total=1`) for server-driven UI paging. */
export function fetchListEndpointsPaged(
  params?: Api.Endpoint.EndpointQuery,
  options?: RequestOptions
) {
  return request<Api.Endpoint.EndpointsPage>({
    url: '/endpoints',
    params: { ...params, with_total: 1 },
    signal: options?.signal,
  })
}

export function fetchGetEndpoint(id: string, options?: RequestOptions) {
  return request<Api.Endpoint.Endpoint>({
    url: `/endpoints/${id}`,
    signal: options?.signal,
  })
}

/** Fetch every matching endpoint in bounded pages (CSV export). */
export async function fetchAllEndpoints(
  params?: Api.Endpoint.EndpointQuery,
  options?: RequestOptions
): Promise<Api.Endpoint.Endpoint[]> {
  const items: Api.Endpoint.Endpoint[] = []
  const limit = 1000
  let offset = 0

  for (;;) {
    const page = await fetchListEndpointsPaged(
      { ...params, limit, offset },
      options
    )
    items.push(...page.items)
    if (!page.items.length || page.items.length < limit) return items
    if (typeof page.total === 'number' && items.length >= page.total)
      return items
    offset += page.items.length
  }
}

/** Endpoints belonging to one webapp origin. */
export function fetchWebAppAPIs(
  params: {
    project_id?: string
    origin: string
    limit?: number
  },
  options?: RequestOptions
) {
  return request<Api.Endpoint.Endpoint[]>({
    url: '/webapp-apis',
    params,
    signal: options?.signal,
  })
}
