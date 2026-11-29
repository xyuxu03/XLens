declare namespace Api {
  namespace Enrich {
    interface ICPRecord {
      domain: string
      service_name?: string
      package_name?: string
      version?: string
      app_name?: string
      unit_name?: string
      nature_name?: string
      main_licence?: string
      service_licence?: string
      content_type_name?: string
      update_record_time?: string
      limit_access?: string
      raw?: Record<string, unknown>
    }

    interface ICPResult {
      query: string
      total: number
      records: ICPRecord[]
      fetched_at: string
      cached: boolean
      pages?: number
    }

    type ICPQueryType = 'web' | 'app' | 'mapp' | 'kapp'

    type TaskStatus = 'pending' | 'running' | 'completed' | 'failed' | 'stopped'

    /** Asynchronous ICP lookup task (console "ICP 备案" page). */
    interface Task {
      id: string
      seq: number
      project_id?: string
      name?: string
      query: string
      query_type: ICPQueryType
      status: TaskStatus
      total: number
      record_count: number
      pages: number
      max_pages?: number
      error?: string
      records?: ICPRecord[]
      created_at: string
      started_at?: string
      finished_at?: string
    }

    interface TaskList {
      items: Task[]
      total: number
      offset: number
      limit: number
      stats?: Record<TaskStatus, number>
    }

    interface TaskBatchResult {
      succeeded: number
      failed: number
      items: { id: string; ok: boolean; error?: string }[]
    }

    interface TaskQuery extends Common.PaginatingParams {
      project_id?: string
      status?: TaskStatus
      /** fuzzy match against the task query text */
      q?: string
    }

    type TaskBatchAction = 'stop' | 'retry' | 'delete'

    interface TaskBatchRequest {
      action: TaskBatchAction
      ids: string[]
    }

    interface CreateTaskRequest {
      project_id?: string
      name?: string
      query: string
      query_type?: ICPQueryType
      max_pages?: number
    }
  }
}
