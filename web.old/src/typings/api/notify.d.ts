declare namespace Api {
  /**
   * namespace Notify — 通知渠道（M11）
   *
   * backend api module: "notifications/channels"
   */
  namespace Notify {
    interface Channel {
      id: string;
      seq: number;
      name: string;
      kind: string;
      config: Record<string, unknown>;
      events: string[];
      enabled: boolean;
      project_id?: string;
      created_at: string;
      updated_at: string;
    }

    interface Request {
      name: string;
      kind: string;
      config: Record<string, unknown>;
      events: string[];
      enabled?: boolean;
      project_id?: string;
    }

    interface EventsResponse {
      events: string[];
      kinds: string[];
    }
  }
}
