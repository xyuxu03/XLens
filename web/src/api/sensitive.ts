import { request } from './http'

/**
 * 敏感信息检测规则目录 (/sensitive/rules)。
 *
 * 作用域由 project_id 决定：空 = 全局目录视图（写操作后端要求
 * system_admin），指定 = 项目生效视图（写操作 admin）。
 */

/** List rules (GET /sensitive/rules, ?project_id&search&source&enabled&…). */
export function fetchListSensitiveRules(params?: Api.Sensitive.RuleListParams) {
  return request<Api.Sensitive.Rule[] | Api.Sensitive.RuleListPage>({
    url: '/sensitive/rules',
    params: {
      project_id: params?.project_id,
      search: params?.search,
      source: params?.source,
      enabled: params?.enabled,
      limit: params?.limit,
      offset: params?.offset,
      with_total: params?.with_total ? 1 : undefined,
    },
  })
}

/** Create a rule (POST /sensitive/rules). Empty project_id = global scope. */
export function fetchCreateSensitiveRule(data: Api.Sensitive.RuleRequestBody) {
  return request<Api.Sensitive.Rule>({
    url: '/sensitive/rules',
    method: 'post',
    data,
  })
}

/** Update a rule (PUT /sensitive/rules/:ref). */
export function fetchUpdateSensitiveRule(
  ref: string,
  data: Api.Sensitive.RuleRequestBody
) {
  return request<Api.Sensitive.Rule>({
    url: `/sensitive/rules/${encodeURIComponent(ref)}`,
    method: 'put',
    data,
  })
}

/** Delete a rule (DELETE /sensitive/rules/:ref ?project_id=). */
export function fetchDeleteSensitiveRule(ref: string, projectId?: string) {
  return request<{ deleted: boolean }>({
    url: `/sensitive/rules/${encodeURIComponent(ref)}`,
    method: 'delete',
    params: { project_id: projectId },
  })
}

/**
 * Enable/disable a rule for one project (override), or globally when
 * project_id is empty (system_admin, custom rules only).
 */
export function fetchSetSensitiveRuleEnabled(
  ref: string,
  enabled: boolean,
  body: Api.Sensitive.RuleEnabledBody = {}
) {
  const payload: Api.Sensitive.RuleEnabledBody = { ...body, enabled }
  return request<Api.Sensitive.Rule | Api.Sensitive.RuleToggleResult>({
    url: `/sensitive/rules/${encodeURIComponent(ref)}/${enabled ? 'enable' : 'disable'}`,
    method: 'post',
    data: payload,
    params: { project_id: payload.project_id },
  })
}
