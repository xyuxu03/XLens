declare namespace Api {
  /**
   * namespace Observation
   *
   * append-only scan history timeline (ADR 0005)
   */
  namespace Observation {
    /** observation state */
    type ObservationState =
      | 'open'
      | 'closed'
      | 'alive'
      | 'dead'
      | 'new'
      | 'gone'
      | 'present'

    interface Observation {
      id: string
      scan_id: string
      stage_id: string
      capability: string
      subject_type: Asset.AssetType
      subject_value: string
      state: ObservationState
      attrs?: Record<string, unknown>
      observed_at: string
    }

    interface ObservationQuery
      extends Common.PaginatingParams, Common.TimeRange {
      scan_id?: string
      stage_id?: string
      capability?: string
      subject_type?: Asset.AssetType
      subject_value?: string
    }

    /** diff between two scans: appeared / disappeared / changed */
    interface ScanDiff {
      appeared: Observation[]
      disappeared: Observation[]
      changed: Observation[]
    }
  }
}
