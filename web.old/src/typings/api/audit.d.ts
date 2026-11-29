declare namespace Api {
  /**
   * namespace Audit — 审计日志（批次 5）
   *
   * backend api module: "audit-logs" (system_admin only)
   */
  namespace Audit {
    interface LogEntry {
      id: string;
      created_at: string;
      actor: string;
      actor_kind: 'user' | 'agent' | 'system';
      action: string;
      object_type?: string;
      object_id?: string;
      detail?: string;
      ip?: string;
    }

    interface ListParams {
      action?: string;
      actor?: string;
      object_type?: string;
      object_id?: string;
      /** RFC3339 or YYYY-MM-DD */
      since?: string;
      until?: string;
      limit?: number;
      offset?: number;
    }

    interface ListResponse {
      items: LogEntry[];
      total: number;
    }
  }
}
