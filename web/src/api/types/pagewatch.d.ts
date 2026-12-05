declare namespace Api {
  /**
   * namespace PageWatch
   *
   * backend api module: "pagewatch" (/page-watches)
   * 页面 / JS 监控。
   *
   * 访问层级：
   *   - 元数据（watch、observation）所有已认证主体可读
   *   - 原始正文与 diff 仅 admin/system_admin（后端强制，viewer 403）
   */
  namespace PageWatch {
    type WatchKind = 'page' | 'js'

    /** change_kind：相对上次状态的变更分类 */
    type ChangeKind = 'status' | 'body' | 'both' | 'unchanged'

    interface Watch {
      id: string
      project_id: string
      /** 已归一化的 http/https URL（无凭据、无默认端口、无锚点） */
      url: string
      kind: WatchKind
      enabled: boolean
      /** 抓取间隔，整数秒（0 表示 cron 模式）——响应与请求同一单位 */
      interval_seconds: number
      cron?: string
      last_status?: number
      last_hash?: string
      last_fetched_at?: string
      last_changed_at?: string
      created_at: string
      updated_at: string
    }

    /** POST /page-watches 请求体；interval_seconds 为整数秒 */
    interface CreateWatchRequest {
      project_id: string
      url: string
      kind?: WatchKind
      enabled?: boolean
      interval_seconds?: number
      cron?: string
    }

    /** PUT /page-watches/:id 部分更新（指针语义的字段才更新） */
    interface UpdateWatchRequest {
      url?: string
      kind?: WatchKind
      enabled?: boolean
      interval_seconds?: number
      cron?: string
    }

    interface WatchListParams {
      project_id: string
      limit?: number
      offset?: number
      with_total?: boolean
    }

    interface WatchListPage {
      items: Watch[]
      total: number
      offset: number
      limit: number
    }

    /** 观测历史元数据行（不含正文） */
    interface Observation {
      id: number
      watch_id: string
      scan_id?: string
      status_code: number
      body_hash: string
      length: number
      similarity: number
      change_kind: ChangeKind
      fetched_at: string
    }

    interface ObservationListParams {
      project_id: string
      limit?: number
      offset?: number
      with_total?: boolean
    }

    interface ObservationListPage {
      items: Observation[]
      total: number
      offset: number
      limit: number
    }

    /** GET /page-watches/:id/observations/latest/content（admin） */
    interface LatestContent {
      body_hash: string
      body: string
      content_type: string
    }

    /** GET /page-watches/:id/observations/:obs/content（admin） */
    interface ObservationContent {
      observation: Observation
      body: string
      content_type: string
    }

    interface DiffParams {
      project_id: string
      from?: number
      to?: number
      lines?: number
    }

    /** GET /page-watches/:id/diff（admin）；大输入截断而非无界运行 */
    interface DiffResult {
      from_hash: string
      to_hash: string
      from_length: number
      to_length: number
      similarity: number
      changed: boolean
      diff: string
      truncated: boolean
    }
  }
}
