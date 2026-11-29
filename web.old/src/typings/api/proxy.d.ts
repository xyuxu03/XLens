declare namespace Api {
  /**
   * namespace Proxy
   *
   * backend api module: outbound proxy pool + traffic capture config
   * (console-managed, DB-persisted — no yaml)
   */
  namespace Proxy {
    /** model.Proxy — one pool entry */
    interface ProxyItem {
      id: string;
      name: string;
      url: string;
      /** http | https | socks5 (derived server-side) */
      scheme: string;
      enabled: boolean;
      note?: string;
      created_at: string;
      updated_at: string;
    }

    /** GET /proxies response */
    interface ProxiesResponse {
      proxies: ProxyItem[];
    }

    /** service.CreateProxyRequest — create/update payload */
    interface CreateProxy {
      name: string;
      url: string;
      note?: string;
      enabled?: boolean;
    }

    /** service.DefaultProxyView — the platform default proxy (id "" = none) */
    interface DefaultProxy {
      id: string;
      name: string;
      url: string;
    }

    /**
     * egress_policy.proxy_id selection values:
     * ''        = inherit the platform default
     * 'direct'  = explicit direct egress
     * '<id>'    = that pool entry
     */
    type ProxySelection = string;
  }
}
