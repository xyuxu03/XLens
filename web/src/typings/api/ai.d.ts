declare namespace Api {
  namespace AI {
    type RunStatus =
      | 'pending'
      | 'running'
      | 'waiting_approval'
      | 'waiting_action'
      | 'completed'
      | 'failed'
      | 'cancelled'
      | 'interrupted';
    type ActionStatus = 'proposed' | 'approved' | 'running' | 'done' | 'failed' | 'rejected' | 'cancelled';
    type Confidence = 'low' | 'medium' | 'high';

    interface Config {
      enabled: boolean;
      provider: 'openai';
      base_url: string;
      model: string;
      api_key?: string;
      clear_api_key?: boolean;
      timeout_seconds: number;
      max_output_tokens: number;
    }

    interface PublicConfig extends Omit<Config, 'api_key' | 'clear_api_key'> {
      api_key_set: boolean;
    }

    interface Run {
      id: string;
      project_id: string;
      scan_id?: string;
      asset_id?: string;
      kind: string;
      mode: 'analyze' | 'assist';
      status: RunStatus;
      action_round: number;
      summary?: string;
      provider: string;
      model: string;
      prompt_version: string;
      model_calls: number;
      input_tokens: number;
      output_tokens: number;
      cache_hit: boolean;
      error?: string;
      created_at: string;
      started_at?: string;
      finished_at?: string;
    }

    interface InsightPayload {
      service_name: string;
      technologies: string[];
      purpose: string;
      priority: 'low' | 'normal' | 'high';
      rationale: string;
      evidence_refs: string[];
    }

    interface Insight {
      id: string;
      run_id: string;
      project_id: string;
      asset_id: string;
      kind: string;
      summary: string;
      labels: string[];
      confidence: Confidence;
      verification: 'inferred' | 'verified' | 'rejected';
      evidence_refs: string[];
      payload: InsightPayload;
      provider: string;
      model: string;
      prompt_version: string;
      evidence_hash: string;
      created_at: string;
    }

    interface AnalyzeResult {
      run: Run;
      insight: Insight;
    }

    interface ActionResult {
      scan_id: string;
      status: string;
      asset_total: number;
      asset_counts: Record<string, number>;
      assets: Array<{ id: string; type: string; value: string }>;
    }

    interface Action {
      id: string;
      run_id: string;
      project_id: string;
      round: number;
      capability: 'subdomain' | 'resolve' | 'port' | 'web' | 'tls' | 'crawl';
      targets: string[];
      rate: 'slow' | 'normal';
      reason: string;
      evidence_refs: string[];
      status: ActionStatus;
      recon_run_id?: string;
      result_summary?: ActionResult;
      error?: string;
      dedupe_key: string;
      created_at: string;
      decided_at?: string;
      finished_at?: string;
    }

    interface AssistRunResult {
      run: Run;
      actions: Action[];
    }

    interface TestResult {
      content: string;
      input_tokens: number;
      output_tokens: number;
    }
  }
}
