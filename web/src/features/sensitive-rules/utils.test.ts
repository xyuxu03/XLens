import { describe, expect, it } from 'vitest'
import { parseKeywordsInput, ruleToFormValues, validateRuleForm } from './utils'

const makeValues = (overrides: Partial<ReturnType<typeof base>> = {}) => ({
  ...base(),
  ...overrides,
})

function base() {
  return {
    id: '',
    name: '内部 SSO Token',
    pattern: '\\b(SSO-[0-9]{24})\\b',
    keywordsText: '',
    severity: 'high',
    valueGroup: -1,
    description: '',
    enabled: true,
  }
}

describe('敏感规则表单校验', () => {
  it('requires a name', () => {
    expect(validateRuleForm(makeValues({ name: '  ' }))).toMatchObject({
      name: '请填写规则名称',
    })
  })

  it('requires a non-empty pattern and rejects empty-string matches', () => {
    expect(validateRuleForm(makeValues({ pattern: '' }))).toMatchObject({
      pattern: '请填写匹配正则',
    })
    expect(validateRuleForm(makeValues({ pattern: '.*' }))).toMatchObject({
      pattern: '正则不能匹配空字符串（会命中每一处文本）',
    })
  })

  it('flags unbalanced regex syntax early', () => {
    expect(validateRuleForm(makeValues({ pattern: '(' }))).toMatchObject({
      pattern: '正则语法无效，请检查括号与转义',
    })
  })

  it('accepts a valid rule', () => {
    expect(validateRuleForm(makeValues())).toEqual({})
  })

  it('normalizes keywords: trim, lowercase, dedupe, drop empties', () => {
    expect(parseKeywordsInput('  SSO ,， token  sso token  ')).toEqual([
      'sso',
      'token',
    ])
    expect(parseKeywordsInput('   ')).toEqual([])
  })

  it('restores form values from a rule row', () => {
    const values = ruleToFormValues({
      id: 'built-in',
      name: 'JWT',
      pattern: 'eyJ[0-9]+',
      keywords: ['eyj'],
      severity: 'high',
      value_group: 1,
      description: 'jwt',
      enabled: false,
      source: 'custom',
    })
    expect(values).toMatchObject({
      id: 'built-in',
      name: 'JWT',
      keywordsText: 'eyj',
      severity: 'high',
      valueGroup: 1,
      enabled: false,
    })
  })
})
