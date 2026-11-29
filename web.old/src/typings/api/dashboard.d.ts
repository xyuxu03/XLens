declare namespace Api {
  /** Full-data dashboard aggregates and global scan event feed. */
  namespace Dashboard {
    type TrendDays = 7 | 30;

    interface OverviewParams {
      project_id?: string;
      days?: TrendDays;
    }

    interface TechnologyCount {
      name: string;
      value: number;
    }

    interface AssetTrendPoint {
      /** UTC calendar day, YYYY-MM-DD */
      date: string;
      /** all newly discovered assets on this day */
      count: number;
      /** vulnerability subset of the newly discovered assets */
      vulnerability_count: number;
    }

    interface ScanTrendPoint {
      /** UTC calendar day, YYYY-MM-DD */
      date: string;
      created: number;
      completed: number;
      failed: number;
    }

    interface Overview {
      project_id?: string;
      days: TrendDays;
      asset_counts: Record<string, number>;
      scan_status_counts: Record<string, number>;
      severity_counts: Record<string, number>;
      technology_top5: TechnologyCount[];
      asset_trend: AssetTrendPoint[];
      scan_trend: ScanTrendPoint[];
      recent_scans: Scan.Scan[];
    }

    interface EventParams {
      /** exclusive backwards cursor used by newest-first reads */
      before_seq?: number;
      /** exclusive forwards cursor used by incremental reads */
      since_seq?: number;
      limit?: number;
      type?: Api.Event.ScanEventType | string;
    }
  }
}
