declare namespace Api {
  /**
   * namespace Event
   *
   * scan event stream (SSE replay, scan_event table)
   */
  namespace Event {
    /** scan event types (12, scheduler + discovery domain events ADR 0009) */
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
      | 'jobs_enqueued'
      | 'asset_discovered'

    interface ScanEvent {
      seq: number
      scan_id: string
      type: ScanEventType
      payload?: Record<string, unknown>
      created_at: string
    }

    /**
     * Event-window item. `seq` is a decimal string because PostgreSQL
     * BIGSERIAL can exceed JavaScript's safe integer range.
     */
    interface WindowEvent {
      seq: string
      scan_id: string
      type: ScanEventType | string
      payload?: Record<string, unknown>
      created_at: string
    }

    /** GET /scans/:id/events/window response (oldest -> newest) */
    interface EventWindow {
      items: WindowEvent[]
      oldest_seq: string
      newest_seq: string
      has_older: boolean
      has_newer: boolean
    }
  }
}
