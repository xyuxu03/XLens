declare namespace Api {
  /**
   * namespace Scan
   *
   * backend api module: "scans" (M4 service.ScanService)
   */
  namespace Scan {
    /** scan lifecycle status */
    type ScanStatus = 'pending' | 'running' | 'pausing' | 'paused' | 'cancelling' | 'completed' | 'failed' | 'cancelled';

    /** stage (task) status */
    type StageStatus = 'pending' | 'running' | 'done' | 'failed' | 'cancelled';

    /** job status */
    type JobStatus = 'queued' | 'leased' | 'running' | 'done' | 'failed' | 'cancelled' | 'dead';

    interface ScanProgress {
      total_jobs: number;
      queued: number;
      leased: number;
      running: number;
      done: number;
      failed: number;
      cancelled: number;
      findings: number;
    }

    /** model.Scan */
    interface Scan {
      id: string;
      /** public ID sequence (1, 2, …): accepted wherever the full id is */
      seq: number;
      project_id: string;
      target_set_id: string;
      pipeline: string;
      policy_snapshot?: Record<string, unknown>;
      /** resolved pipeline spec snapshot (ADR 0010 custom pipelines) */
      spec_snapshot?: Api.Pipeline.Spec;
      status: ScanStatus;
      progress: ScanProgress;
      error?: string;
      created_at: string;
      started_at?: string;
      finished_at?: string;
    }

    /** service.ScanDiff (new assets discovered by a scan, M11) */
    interface ScanDiff {
      scan_id: string;
      since: string;
      total: number;
      by_type: Record<string, number>;
      assets: Asset.Asset[];
    }

    interface StageInput {
      from: string;
      convert?: string;
      feedback?: boolean;
    }

    interface StageFeedback {
      enabled: boolean;
      max_rounds?: number;
      budget?: number;
    }

    /** model.Stage */
    interface Stage {
      id: string;
      scan_id: string;
      name: string;
      capability: string;
      status: StageStatus;
      round: number;
      deps?: string[];
      inputs?: StageInput[];
      feedback?: StageFeedback;
      optional?: boolean;
      batch?: number;
      policy_snapshot?: Record<string, unknown>;
      total_jobs: number;
      done_jobs: number;
      failed_jobs: number;
      findings: number;
      budget_used: number;
      error?: string;
      created_at: string;
      started_at?: string;
      finished_at?: string;
    }

    /** service.ScanDetail: a scan with its stages (flattened) */
    interface ScanDetail extends Scan {
      stages: Stage[];
    }

    /** model.Job */
    interface Job {
      id: string;
      scan_id: string;
      stage_id: string;
      capability: string;
      input_kind: string;
      inputs: Record<string, unknown>[];
      status: JobStatus;
      attempt: number;
      max_attempts: number;
      error?: string;
      created_at: string;
      started_at?: string;
      finished_at?: string;
    }

    /** target.Skipped: a rejected raw target with reason */
    interface Skipped {
      raw: string;
      reason: string;
    }

    /** service.CreateScanRequest */
    interface CreateScanRequest {
      project_id: string;
      name?: string;
      targets: string[];
      preset?: Policy.PolicyPreset;
      pipeline?: string;
      /** discovery strategy (ADR 0009); takes precedence over pipeline */
      strategy?: string;
      /** strategy advanced params */
      params?: Meta.DiscoveryParams;
      override?: Policy.ScanPolicy;
      confirm?: boolean;
    }

    /** service.CreateScanResult */
    interface CreateScanResult {
      scan?: Scan;
      estimate?: Policy.ExpansionEstimate;
      requires_confirmation: boolean;
      skipped?: Skipped[];
    }

    /** pause mode (drain in-flight jobs | graceful wait completion) */
    type PauseMode = 'drain' | 'graceful';

    /** service.ScanResults */
    interface ScanResults {
      scan_id: string;
      assets: Asset.Asset[];
      observations: Observation.Observation[];
    }

    /** One raw target of a scan's target set. */
    interface Target {
      value: string;
      [k: string]: any;
    }

    /** service.TargetSetView */
    interface TargetSetView {
      target_set: { id: string; count: number; [k: string]: any };
      targets: Target[];
      from_seq: number;
      next_seq: number;
    }

    interface ListScansParams extends Common.PaginatingParams {
      project_id?: string;
      /** single status filter (backend takes one `status` query param) */
      status?: ScanStatus;
    }
  }
}
