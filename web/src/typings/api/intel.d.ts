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
  }
}
