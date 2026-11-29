declare namespace Api {
  /**
   * namespace Event
   *
   * scan event stream (SSE replay, scan_event table)
   */
  namespace Event {
    /** scan event types (15, scheduler + discovery domain events ADR 0009) */
    type ScanEventType =
      | 'scan_started'
      | 'scan_completed'
      | 'scan_failed'
      | 'scan_cancelled'
      | 'scan_paused'
      | 'scan_resumed'
      | 'stage_started'
      | 'stage_done'
      | 'stage_failed'
      | 'stage_cancelled'
      | 'stage_appended'
      | 'stage_feedback'
      | 'jobs_enqueued'
      | 'asset_discovered';

    interface ScanEvent {
      seq: number;
      scan_id: string;
      type: ScanEventType;
      payload?: Record<string, unknown>;
      created_at: string;
    }  }
}
