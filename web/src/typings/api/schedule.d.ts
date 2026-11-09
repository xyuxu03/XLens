declare namespace Api {
  /**
   * namespace Schedule — 定时调度（M11）
   *
   * backend api module: "schedules"
   */
  namespace Schedule {
    /** model.Schedule */
    interface Schedule {
      id: string;
      seq: number;
      name: string;
      project_id: string;
      strategy?: string;
      pipeline?: string;
      preset: string;
      targets: string[];
      kind: 'cron' | 'once' | 'monitor';
      cron?: string;
      run_at?: string;
      enabled: boolean;
      created_by?: string;
      created_at: string;
      updated_at: string;
      last_run_at?: string;
      next_run_at?: string;
      last_scan_id?: string;
      run_count: number;
      last_error?: string;
    }

    interface Request {
      name?: string;
      project_id: string;
      strategy?: string;
      pipeline?: string;
      preset?: Policy.PolicyPreset;
      targets: string[];
      kind?: 'cron' | 'once' | 'monitor';
      cron?: string;
      run_at?: string;
      enabled?: boolean;
    }
  }
}
