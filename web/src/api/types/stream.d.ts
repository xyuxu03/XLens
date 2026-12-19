declare namespace Api {
  /**
   * namespace Stream
   *
   * Console realtime capability flags and SSE message payloads.
   * `id` on the SSE frame is a notification cursor (v1.<instance>.<counter>),
   * never a database event `seq` or a public `scan.seq`.
   */
  namespace Stream {
    interface ConsoleCapabilities {
      stream_version?: number
      event_window?: boolean
      compact_scans?: boolean
      aggregate_counts?: boolean
      scan_stream?: boolean
      scope_stream?: boolean
    }

    type EventName =
      | 'ready'
      | 'snapshot'
      | 'changed'
      | 'log'
      | 'scope_changed'
      | 'terminal'
      | 'reset'
      | 'removed'
      | 'access_revoked'
      | 'draining'
      | 'message'

    interface ReadyData {
      v?: number
      instance?: string
      heartbeat_seconds?: number
      resume_window_seconds?: number
      [key: string]: unknown
    }

    interface SnapshotData {
      v?: number
      scan_id: string
      status: Api.Scan.ScanStatus
      progress?: Partial<Api.Scan.ScanProgress>
      progress_at?: string
      observed_at?: string
      name?: string
      target_count?: number
      target_preview?: string[]
      allowed_actions?: string[]
      stage_summary?: Array<Record<string, unknown>>
      error?: string
      [key: string]: unknown
    }

    interface ChangedData {
      v?: number
      scan_id: string
      resources: string[]
      latest_event_seq?: string | number
      [key: string]: unknown
    }

    interface TerminalData {
      v?: number
      scan_id: string
      status: Api.Scan.ScanStatus
      latest_event_seq?: string | number
      [key: string]: unknown
    }

    interface ScopeChangedData {
      v?: number
      project_id?: string
      scope?: string
      resources?: string[]
      scan_ids?: string[]
      [key: string]: unknown
    }

    interface ResetData {
      v?: number
      reason?: string
      [key: string]: unknown
    }

    interface RemovedData {
      v?: number
      scan_id?: string
      id?: string
      [key: string]: unknown
    }

    interface DrainingData {
      v?: number
      retry_after_ms?: number
      [key: string]: unknown
    }
  }
}
