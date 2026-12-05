/** 敏感规则的严重度/作用域常量与表单校验（服务端是最终裁判，这里只做前置反馈）。 */

export const RULE_SEVERITIES = [
  'info',
  'low',
  'medium',
  'high',
  'critical',
] as const

/** 关键词输入（逗号/空白分隔）→ 小写去重列表；空项丢弃。 */
export function parseKeywordsInput(raw: string): string[] {
  const seen = new Set<string>()
  return raw
    .split(/[,，\s]+/)
    .map((item) => item.trim().toLowerCase())
    .filter((item) => {
      if (!item || seen.has(item)) return false
      seen.add(item)
      return true
    })
}

export type RuleFormValues = {
  id: string
  name: string
  pattern: string
  keywordsText: string
  severity: string
  valueGroup: number
  description: string
  enabled: boolean
}

export type RuleFormIssues = Partial<Record<'name' | 'pattern', string>>

/**
 * 保存前的本地校验：必填、非法正则提前报（JS 语法与 RE2 不完全一致，
 * 错过的一律由后端 422 兜底）。返回可渲染的 issues。
 */
export function validateRuleForm(values: RuleFormValues): RuleFormIssues {
  const issues: RuleFormIssues = {}
  if (!values.name.trim()) {
    issues.name = '请填写规则名称'
  }
  if (!values.pattern.trim()) {
    issues.pattern = '请填写匹配正则'
  } else {
    try {
      const probing = new RegExp(values.pattern)
      if (probing.test('')) {
        issues.pattern = '正则不能匹配空字符串（会命中每一处文本）'
      }
    } catch {
      issues.pattern = '正则语法无效，请检查括号与转义'
    }
  }
  return issues
}

/** 从 Rule 行还原表单值（编辑模式）。 */
export function ruleToFormValues(rule: Api.Sensitive.Rule): RuleFormValues {
  return {
    id: rule.id,
    name: rule.name,
    pattern: rule.pattern,
    keywordsText: (rule.keywords ?? []).join(', '),
    severity: rule.severity || 'medium',
    valueGroup: rule.value_group ?? -1,
    description: rule.description ?? '',
    enabled: rule.enabled,
  }
}
