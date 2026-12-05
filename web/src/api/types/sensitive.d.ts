declare namespace Api {
  /**
   * namespace Sensitive
   *
   * backend api module: "sensitive" (/sensitive/rules) — 敏感信息检测规则目录。
   *
   * 两种作用域：
   *   - project_id 为空：全局目录视图（仅全局自定义规则；写操作 system_admin）
   *   - project_id 指定：项目生效视图 = builtin + 全局自定义 + 项目自定义，
   *     已应用该项目的启用/停用覆盖
   */
  namespace Sensitive {
    type RuleSource = 'builtin' | 'custom'

    /** service/sensitive.Rule（生效视图，enabled 已应用覆盖） */
    interface Rule {
      id: string
      /** 仅自定义规则返回；builtin 不带该字段 */
      project_id?: string
      name: string
      pattern: string
      keywords?: string[]
      severity: string
      value_group?: number
      description?: string
      enabled: boolean
      source: RuleSource
      /** builtin 规则为 0 值（目录常量无行级时间） */
      created_at?: string
      updated_at?: string
    }

    /** GET /sensitive/rules 查询参数 */
    interface RuleListParams {
      /** 空 = 全局目录视图 */
      project_id?: string
      search?: string
      source?: RuleSource
      enabled?: boolean
      limit?: number
      offset?: number
      /** 1 → {items,total,offset,limit} 包络 */
      with_total?: boolean
    }

    interface RuleListPage {
      items: Rule[]
      total: number
      offset: number
      limit: number
    }

    /** 创建/更新请求体（project_id 空串 = 全局作用域） */
    interface RuleRequestBody {
      project_id?: string
      id?: string
      name: string
      pattern: string
      keywords?: string[]
      severity?: string
      value_group?: number
      description?: string
      enabled?: boolean
    }

    /** POST /sensitive/rules/:ref/enable 请求体（query 表单亦可） */
    interface RuleEnabledBody {
      /** 空 = 全局目录开关（system_admin，仅自定义规则） */
      project_id?: string
      enabled?: boolean
    }

    interface RuleToggleResult {
      updated?: boolean
      enabled?: boolean
    }
  }
}
