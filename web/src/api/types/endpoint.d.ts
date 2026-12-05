declare namespace Api {
  /**
   * namespace Endpoint
   *
   * backend api module: "endpoints" / "apis" (M6)
   */
  namespace Endpoint {
    type EndpointSource =
      | 'openapi'
      | 'graphql'
      | 'katana'
      | 'js'
      | 'form'
      | 'response'
      | 'manual'
    type EndpointConfidence = 'authoritative' | 'candidate' | 'weak'

    interface Param {
      name: string
      in?: 'query' | 'path' | 'body' | 'header' | 'response'
      type?: string
    }

    interface Endpoint {
      id: string
      project_id: string
      method: string
      url: string
      params?: Param[]
      content_type?: string
      status_code?: number
      source: EndpointSource
      confidence: EndpointConfidence
      auth_required?: boolean
      /** the asset URL this endpoint was mined from (JS file / page / spec) */
      from?: string
      first_seen: string
      last_seen: string
    }

    interface EndpointQuery extends Common.PaginatingParams {
      project_id?: string
      method?: string
      search?: string
      source?: EndpointSource
      host?: string
      path?: string
      status?: number
      auth_required?: boolean
      param?: string
      confidence?: EndpointConfidence
    }
    /** paged envelope (with_total=1) */
    interface EndpointsPage {
      items: Endpoint[]
      total: number
      offset: number
      limit: number
    }
  }
}
