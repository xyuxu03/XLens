declare namespace Api {
  namespace Intel {
    interface GitHubItem {
      name: string;
      path: string;
      html_url: string;
      sha: string;
      score?: number;
      repo: string;
      repo_url: string;
      private: boolean;
    }

    interface GitHubResult {
      query: string;
      total: number;
      incomplete_results: boolean;
      items: GitHubItem[];
      rate_limit_remaining: number;
      rate_limit_reset?: string;
      fetched_at: string;
    }

    interface CVEItem {
      id: string;
      published?: string;
      last_modified?: string;
      severity?: string;
      score?: number;
      description: string;
      url: string;
      cwe?: string;
    }

    interface CVEResult {
      query: string;
      total: number;
      items: CVEItem[];
      fetched_at: string;
    }

    type MonitorKind = 'github' | 'cve';

    interface Monitor {
      id: string;
      seq: number;
      name: string;
      kind: MonitorKind;
      query: string;
      cron: string;
      enabled: boolean;
      run_count: number;
      last_run_at?: string;
      next_run_at?: string;
      last_error?: string;
      created_at: string;
      updated_at: string;
    }

    interface MonitorRequest {
      name?: string;
      kind?: MonitorKind;
      query: string;
      cron: string;
      enabled?: boolean;
    }

    interface MonitorResult {
      id: string;
      monitor_id: string;
      kind: MonitorKind;
      fingerprint: string;
      title: string;
      url: string;
      severity?: string;
      description?: string;
      first_seen: string;
      last_seen: string;
    }

    interface MonitorRun {
      id: string;
      monitor_id: string;
      status: 'running' | 'completed' | 'failed';
      total: number;
      new_count: number;
      error?: string;
      started_at: string;
      finished_at?: string;
    }

    interface MonitorView {
      monitor: Monitor;
      results?: MonitorResult[];
      runs?: MonitorRun[];
    }
  }
}

declare namespace Api {
  namespace Enrich {
    interface EnrichmentStatus {
      github_configured: boolean;
      cve_configured: boolean;
    }

    interface EnrichmentConfig {
      github_token?: string;
      cve_api_key?: string;
    }
  }
}
