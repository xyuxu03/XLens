declare namespace Api {
  /**
   * namespace Asset
   *
   * backend api module: "assets"
   * 15 asset types + 12 relations (core/asset)
   */
  namespace Asset {
    /** asset type (16) */
    type AssetType =
      | 'domain'
      | 'subdomain'
      | 'ip'
      | 'cidr'
      | 'port'
      | 'service'
      | 'url'
      | 'technology'
      | 'certificate'
      | 'asn'
      | 'cdn'
      | 'waf'
      | 'vulnerability'
      | 'endpoint'
      | 'webapp'
      | 'secret';

    /** relation (12) */
    type Relation =
      | 'subdomain_of'
      | 'cnames_to'
      | 'resolves_to'
      | 'binds_on'
      | 'listens_on'
      | 'served_by'
      | 'belongs_to'
      | 'uses_tech'
      | 'has_vuln'
      | 'issued_for'
      | 'announced_by'
      | 'protected_by';

    interface Asset {
      id: string;
      project_id: string;
      type: AssetType;
      value: string;
      attrs?: Record<string, unknown>;
      tags?: string[];
      source?: string;
      source_scan_id?: string;
      first_seen: string;
      last_seen: string;
    }

    interface Edge {
      id: string;
      project_id: string;
      src_id: string;
      dst_id: string;
      relation: Relation;
      attrs?: Record<string, unknown>;
      first_seen: string;
      last_seen: string;
    }

    interface AssetQuery extends Common.PaginatingParams {
      project_id?: string;
      /** asset type filter; comma separated for merged multi-type lists */
      type?: string;
      /** comma-separated asset IDs */
      ids?: string;
      tag?: string;
      scan_id?: string;
      source?: string;
      /** 仅返回 first_seen >= since 的资产（如 "24h"、"7d" 或 RFC3339） */
      since?: string;
      /** 仅返回 last_seen 不早于该时间的资产 */
      last_seen_since?: string;
      search?: string;
      /** vulnerability severity filter (critical,high,medium,low,info); comma-separated for multiple */
      severity?: string;
      /** comma-separated HTTP status codes, e.g. 200,301 */
      status_code?: string;
      auth_required?: boolean | 'true' | 'false';
      include_suppressed?: '1' | 'true';
      /** allowlisted attribute filters: attr_title, attr_server, attr_template_id, ... */
      [key: `attr_${string}`]: string | undefined;
    }

    /** asset graph: node + edges + peers (service.AssetGraph) */
    interface AssetGraph {
      asset: Asset;
      edges: Edge[];
      peers: Asset[];
    }

    /** asset type counts (derived client-side; backend has no counts endpoint in M4) */
    interface AssetTypeCounts {
      type: AssetType;
      count: number;
    }
    /** paged envelope (with_total=1) */
    interface AssetsPage {
      items: Asset[];
      total: number;
      offset: number;
      limit: number;
    }
  }
}
