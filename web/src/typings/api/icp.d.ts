declare namespace Api {
  namespace Enrich {
    interface ICPRecord {
      domain: string;
      service_name?: string;
      unit_name?: string;
      nature_name?: string;
      main_licence?: string;
      service_licence?: string;
      content_type_name?: string;
      update_record_time?: string;
      limit_access?: string;
      raw?: Record<string, unknown>;
    }

    interface ICPResult {
      query: string;
      total: number;
      records: ICPRecord[];
      fetched_at: string;
      cached: boolean;
    }
  }
}
