declare namespace Api {
  /**
   * namespace Project
   *
   * backend api module: "projects"
   */
  namespace Project {
    /** project egress policy (backend keys, service.validateEgress) */
    type EgressPolicy = {
      deny_private?: boolean
      deny_metadata?: boolean
      /**
       * outbound proxy selection: '' = platform default, 'direct' = explicit
       * direct egress, or a proxy pool entry id (设置 → 代理)
       */
      proxy_id?: Api.Proxy.ProxySelection
      allow_cidrs?: string[]
      deny_cidrs?: string[]
      [key: string]: unknown
    }

    /** project HTTP auth material applied to web-facing scans (config.auth) */
    type Auth = {
      /** extra request headers, e.g. { Authorization: 'Bearer …' } */
      headers?: Record<string, string>
      /** raw Cookie header value, e.g. "session=abc; token=xyz" */
      cookies?: string
    }

    interface Project {
      id: string
      /** public ID sequence (1, 2, …): shown in the UI and accepted by APIs/MCP */
      seq: number
      name: string
      group?: string
      scope_domains: string[]
      scope_cidrs: string[]
      egress_policy?: EgressPolicy
      config?: Record<string, unknown>
      created_at: string
    }

    /**
     * GET /projects/scan-counts — project id → scan task count (all statuses).
     *
     * Aggregated server-side so project lists no longer fire one request per
     * project row.
     */
    type ScanCounts = Record<string, number>

    interface CreateProject {
      name: string
      group?: string
      scope_domains?: string[]
      scope_cidrs?: string[]
      egress_policy?: EgressPolicy
    }

    interface UpdateProjectScope {
      scope_domains: string[]
      scope_cidrs: string[]
    }

    interface UpdateProjectEgress {
      egress_policy: EgressPolicy
    }

    interface UpdateProjectAuth {
      auth: Auth | null
    }
  }
}
