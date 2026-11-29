declare namespace Api {
  /**
   * namespace Target
   *
   * backend api module: "targets" (M4 only exposes POST /targets/parse —
   * parse + normalization preview; targets are carried inline by scans).
   */
  namespace Target {
    /** target type */
    type TargetType =
      | 'domain'
      | 'subdomain'
      | 'ip'
      | 'ip_range'
      | 'cidr'
      | 'asn'
      | 'url'

    /** model.Target */
    interface Target {
      id: string
      target_set_id: string
      seq: number
      type: TargetType
      value: string
      state: 'pending' | 'expanded' | 'done' | 'skipped'
      expanded_from?: string
    }

    /** service.ParsePreview: target parse + normalization preview */
    interface ParsePreview {
      targets: Target[]
      skipped?: Scan.Skipped[]
      by_type: Partial<Record<TargetType, number>>
      count: number
    }

    interface ParseTargetsRequest {
      targets: string[]
    }
  }
}
