declare namespace Api {
  /** 规则中心：Nuclei 模板、文本字典、指纹与误报黑名单预留。 */
  namespace Rules {
    interface Template {
      /** 当前文件路径；禁用模板指向 data/nuclei-templates-disabled。 */
      path: string
      id: string
      name: string
      severity: string
      tags?: string[]
      description?: string
      /** 仅 managed=true 允许编辑、删除和启停。 */
      managed: boolean
      enabled: boolean
      /** community = 官方 nuclei-templates；custom = 根目录精选模板或 custom/ 下的自建模板。 */
      origin: 'community' | 'custom'
    }

    interface TemplateQuery {
      search?: string
      severity?: string
      tag?: string
      scope?: 'community' | 'custom'
      managed?: '0' | '1'
      enabled?: '0' | '1'
      include_disabled?: '1'
      offset?: number
      limit?: number
      refresh?: '1'
    }

    interface TemplatePage {
      items: Template[]
      total: number
      offset: number
      limit: number
    }

    interface TemplateSource {
      path: string
      source: string
      managed: boolean
      enabled: boolean
    }

    interface TemplateWriteRequest {
      /** 新建时为受管根目录下的相对路径；编辑时为当前完整 path。 */
      path: string
      source: string
    }

    interface DryRunRequest {
      project_id: string
      target: string
      path: string
    }

    interface DryRunResult {
      scan_id: string
      template_id: string
      scan: Api.Scan.Scan
    }

    interface Stats {
      /** 启用模板数。 */
      total: number
      dirs: string[]
      by_severity: Record<string, number>
      managed: number
      disabled: number
      /** 移植/自建模板数。 */
      custom: number
      /** 官方 nuclei 模板数。 */
      community: number
    }

    interface SyncStatus {
      status: 'idle' | 'running' | 'completed' | 'failed'
      running: boolean
      extracted: number
      total: number
      source?: string
      error?: string
      started_at?: string
      finished_at?: string
    }

    interface Fingerprint {
      id: string
      name: string
      field:
        | 'body'
        | 'title'
        | 'server'
        | 'headers'
        | 'url'
        | 'cert'
        | 'favicon'
      pattern: string
      regex: boolean
      created_at: string
      updated_at: string
    }

    /** 字典类别：entry = 普通词条字典；credential = 弱口令用户名/密码字典。 */
    type DictionaryKind = 'entry' | 'credential'

    /** credential 字典内条目的分组。 */
    type DictionaryEntryKind = 'username' | 'password'

    /** 字典卡片：标题/描述均来自后端，前端不做硬编码。 */
    interface Dictionary {
      name: string
      title: string
      description: string
      kind: DictionaryKind
      entries: number
      /** 仅 credential 字典返回。 */
      usernames?: number
      /** 仅 credential 字典返回。 */
      passwords?: number
      /** 是否偏离内置默认内容。 */
      modified: boolean
    }

    interface DictionaryEntriesQuery {
      name: string
      /** credential 字典必传。 */
      kind?: DictionaryEntryKind
      search?: string
      offset?: number
      limit?: number
    }

    interface DictionaryEntriesPage {
      items: DictionaryEntry[]
      total: number
      offset: number
      limit: number
      modified: boolean
    }

    interface DictionaryEntry {
      id: number
      value: string
      /** 仅 credential 字典返回。 */
      kind?: DictionaryEntryKind
    }

    interface DictionaryEntriesWriteRequest {
      name: string
      values: string[]
      /** credential 字典必传。 */
      kind?: DictionaryEntryKind
    }

    interface DictionaryEntriesWriteResult {
      added: number
      skipped: number
    }

    interface DictionaryDeleteResult {
      deleted: number
    }

    interface DictionaryResetResult {
      entries: number
    }

    interface CDNRule {
      id: string
      provider: string
      cidrs: string[]
      cname_suffixes: string[]
      enabled: boolean
      created_at: string
      updated_at: string
    }

    interface CDNRuleWriteRequest {
      provider: string
      cidrs: string[]
      cname_suffixes: string[]
      enabled: boolean
    }

    interface FalsePositive {
      id: string
      project_id?: string
      template_id: string
      target: string
      matcher?: string
      reason?: string
      enabled: boolean
      created_by?: string
      created_at: string
      updated_at: string
    }

    interface FalsePositiveWriteRequest {
      project_id?: string
      template_id: string
      target: string
      matcher?: string
      reason?: string
      enabled?: boolean
    }
  }
}
