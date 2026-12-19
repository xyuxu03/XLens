declare namespace Api {
  /**
   * namespace Scan
   *
   * backend api module: "scans" (M4 service.ScanService)
   */
  namespace Scan {
    /** scan lifecycle status */
    type ScanStatus =
      | 'pending'
      | 'running'
      | 'pausing'
      | 'paused'
      | 'cancelling'
      | 'completed'
      | 'failed'
      | 'cancelled'

    /** stage (task) status */
    type StageStatus = 'pending' | 'running' | 'done' | 'failed' | 'cancelled'

    /** job status */
    type JobStatus =
      | 'queued'
      | 'leased'
      | 'running'
      | 'done'
      | 'failed'
      | 'cancelled'
      | 'dead'

    interface ScanProgress {
      total_jobs: number
      queued: number
      leased: number
      running: number
      done: number
      failed: number
      cancelled: number
      findings: number
    }

    /**
     * GET /scans/status-counts — per-status totals for one project scope.
     *
     * `all` counts every valid task regardless of status; the remaining
     * fields are the status tabs (unknown statuses may be returned as extra
     * keys and must default to 0 on the client).
     */
    interface StatusCounts {
      all: number
      running: number
      pending: number
      completed: number
      failed: number
      paused: number
      cancelled: number
      [status: string]: number
    }

    /** model.Scan */
    interface Scan {
      id: string
      /** public ID sequence (1, 2, …): accepted wherever the full id is */
      seq: number
      project_id: string
      target_set_id: string
      /** multi-target batch this scan belongs to */
      batch_id?: string
      /** schedule this scan was created from (additive) */
      schedule_id?: string
      /** optional on backends that include display/search fields in scan lists */
      name?: string
      targets?: string[]
      /** compact list/summary views (additive; older servers omit them) */
      target_count?: number
      target_preview?: string[]
      /**
       * Server-derived UI hint (`view`, `report`, `results`, `diff`, `events`,
       * `pause`, `resume`, `cancel`, `retry`, `restart`, `delete`). The write
       * path re-checks every action.
       */
      allowed_actions?: string[]
      pipeline: string
      policy_snapshot?: Record<string, unknown>
      status: ScanStatus
      progress: ScanProgress
      error?: string
      created_at: string
      started_at?: string
      finished_at?: string
    }

    /** service.ScanSummaryHeader — lightweight task header (no policy snapshot). */
    interface ScanSummaryHeader {
      id: string
      seq: number
      project_id: string
      target_set_id: string
      batch_id?: string
      schedule_id?: string
      name?: string
      pipeline: string
      status: ScanStatus
      progress: ScanProgress
      error?: string
      created_at: string
      started_at?: string
      finished_at?: string
    }

    /**
     * GET /scans/:id?view=summary — task header + stage summary + authoritative
     * target count and a bounded preview. Older servers return the flat
     * `ScanDetail`; `fetchGetScanSummary` normalizes both shapes.
     */
    interface ScanDetailSummary {
      scan: ScanSummaryHeader
      stages: Stage[]
      target_count: number
      target_preview?: string[]
      allowed_actions?: string[]
    }

    /** service.ScanDiff (new assets discovered by a scan, M11) */
    interface ScanDiff {
      scan_id: string
      since: string
      asset_type?: string
      /** authoritative aggregate count for the scope */
      total: number
      /** how many detail rows this response carries (bounded on large scans) */
      included?: number
      /** total > included */
      truncated?: boolean
      by_type: Record<string, number>
      assets: Asset.Asset[]
    }

    /**
     * GET /scans/:id/diff?view=paged — aggregate totals + one detail page.
     * `total` is the count for the requested type filter; `scope_total` is the
     * count across every type ("全部").
     */
    interface ScanDiffPaged {
      scan_id: string
      since: string
      asset_type?: string
      total: number
      scope_total: number
      by_type: Record<string, number>
      assets: Asset.Asset[]
      offset: number
      limit: number
      included: number
      has_more: boolean
      truncated: boolean
    }

    interface StageInput {
      from: string
      convert?: string
    }

    /** model.Stage */
    interface Stage {
      id: string
      scan_id: string
      name: string
      capability: string
      ordinal?: number
      status: StageStatus
      deps?: string[]
      inputs?: StageInput[]
      optional?: boolean
      batch?: number
      policy_snapshot?: Record<string, unknown>
      total_jobs: number
      done_jobs: number
      failed_jobs: number
      findings: number
      error?: string
      created_at: string
      started_at?: string
      finished_at?: string
    }

    /** service.ScanDetail: a scan with its stages (flattened) */
    interface ScanDetail extends Scan {
      stages: Stage[]
    }

    /** model.Job */
    interface Job {
      id: string
      scan_id: string
      stage_id: string
      capability: string
      input_kind: string
      inputs: Record<string, unknown>[]
      status: JobStatus
      attempt: number
      max_attempts: number
      error?: string
      created_at: string
      started_at?: string
      finished_at?: string
    }

    /** target.Skipped: a rejected raw target with reason */
    interface Skipped {
      raw: string
      reason: string
    }

    /** Existing-asset selection used to create an immutable scan target snapshot. */
    interface AssetSelectionQuery {
      types: Asset.AssetType[]
      search?: string
      source?: string
      severity?: string
      attrs?: Record<string, string>
      status_codes?: number[]
      auth_required?: boolean
      tag?: string
      scan_id?: string
      /** RFC3339 timestamp */
      since?: string
    }

    /** service.CreateScanRequest */
    interface CreateScanRequest {
      project_id: string
      name?: string
      targets: string[]
      asset_ids?: string[]
      asset_query?: AssetSelectionQuery
      preset?: Policy.PolicyPreset
      pipeline?: string
      /** discovery strategy (ADR 0009); takes precedence over pipeline */
      strategy?: string
      /** strategy advanced params */
      params?: Meta.DiscoveryParams
      override?: Partial<Policy.ScanPolicy>
      confirm?: boolean
    }

    /** service.CreateScanResult */
    interface CreateScanResult {
      scan?: Scan
      estimate?: Policy.ExpansionEstimate
      requires_confirmation: boolean
      skipped?: Skipped[]
    }

    /** pause mode (drain in-flight jobs | graceful wait completion) */
    type PauseMode = 'drain' | 'graceful'

    type BatchScanAction = 'pause' | 'resume' | 'cancel' | 'retry' | 'delete'

    interface BatchScansRequest {
      action: BatchScanAction
      ids: string[]
      mode?: PauseMode
    }

    interface BatchScanItem {
      id: string
      ok: boolean
      error?: string
      /** persisted status of the scan when the action failed (backend `status`) */
      status?: string
      /** alias used by some backend projections */
      current_status?: string
    }

    interface BatchScansResponse {
      succeeded: number
      failed: number
      items: BatchScanItem[]
    }

    /** service.ScanResults */
    interface ScanResults {
      scan_id: string
      assets: Asset.Asset[]
      /** omitted when include_observations=0 */
      observations?: Observation.Observation[]
      asset_type?: string
      total?: number
      offset?: number
      limit?: number
    }

    /** service.ObservationList — GET /scans/:id/observations */
    interface ObservationList {
      scan_id?: string
      subject_type?: string
      items: Observation.Observation[]
      total?: number
      offset?: number
      limit?: number
    }

    /** service.ScanReport (JSON export) — additive scope metadata. */
    interface ScanReport {
      generated_at?: string
      snapshot_at?: string
      scan_active?: boolean
      scan?: ScanDetail
      new_assets?: ScanDiff
      assets?: Asset.Asset[]
      observations?: Observation.Observation[]
      asset_counts?: Record<string, number>
      assets_total?: number
      assets_included?: number
      assets_truncated?: boolean
      observations_total?: number
      observations_included?: number
      observations_truncated?: boolean
      targets_total?: number
      targets_included?: number
      targets_truncated?: boolean
    }

    /** service.ScanSummary — per-type asset counts + aggregate progress.
     *  Powers the 概览 tab and per-tab badge counts. */
    interface ScanSummary {
      scan_id: string
      asset_counts: Record<string, number>
      progress: {
        total_jobs: number
        done: number
        failed: number
        findings: number
        [k: string]: number
      }
    }

    /** One raw target of a scan's target set. */
    interface Target {
      value: string
      [k: string]: unknown
    }

    /** service.TargetSetView */
    interface TargetSetView {
      target_set?: {
        id: string
        count: number
        name?: string
        by_type?: Record<string, number>
        [k: string]: unknown
      }
      targets: Target[]
      from_seq: number
      next_seq: number
      /** number of targets loaded through this page (next_seq) */
      loaded?: number
      /** whether more targets follow */
      has_more?: boolean
      /** additive total alias (authoritative count is target_set.count) */
      total?: number
    }

    interface ListScansParams extends Common.PaginatingParams {
      project_id?: string
      /** single status filter (backend takes one `status` query param) */
      status?: ScanStatus
      /** backend-wide task name, target and pipeline search */
      search?: string
      /** discovery strategy/pipeline filter */
      strategy?: string
      /** only scans fanned out from this batch */
      batch_id?: string
      /** with_total=1 makes the backend return {items,total} instead of a bare array */
      with_total?: boolean
      /** lightweight list projection (target_count + preview, no policy snapshot) */
      view?: 'compact'
    }

    type BatchStatus =
      | 'pending'
      | 'running'
      | 'partial'
      | 'completed'
      | 'failed'
      | 'cancelled'

    /** model.Batch: one submission fanned out into independent per-target scans */
    interface Batch {
      id: string
      seq: number
      project_id: string
      name: string
      strategy: string
      preset?: string
      params?: Meta.DiscoveryParams
      status: BatchStatus
      target_count: number
      scan_ids?: string[]
      created_at: string
      finished_at?: string
    }

    /** service.CreateBatchRequest */
    interface CreateBatchRequest {
      project_id: string
      name?: string
      targets: string[]
      strategy: string
      preset?: Policy.PolicyPreset
      params?: Meta.DiscoveryParams
      override?: Partial<Policy.ScanPolicy>
      confirm?: boolean
    }

    /** GET /batches — bare `{items}` envelope (no total field). */
    interface BatchList {
      items: Batch[]
    }

    /** service.BatchView */
    interface BatchView {
      /** absent on the 202 confirmation preview */
      batch?: Batch
      scans: Scan[]
      /** per-target creation failures (partial create is still usable) */
      errors?: Record<string, string>
      requires_confirmation?: boolean
      /** per-target expansion estimates returned by the 202 preview */
      estimates?: Record<string, CreateScanResult>
    }

    /** service.BatchResults */
    interface BatchResults {
      batch: Batch
      scans: Scan[]
      asset_counts: Record<string, number>
      total: number
      errors?: Record<string, string>
    }
  }
}
