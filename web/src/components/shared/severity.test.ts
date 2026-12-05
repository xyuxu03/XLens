import { describe, expect, it } from 'vitest'
import { SEVERITY_LABELS, SEVERITY_ORDER, toSeverity } from './severity'

describe('SEVERITY_ORDER', () => {
  it('orders severities from most to least severe', () => {
    expect(SEVERITY_ORDER).toEqual([
      'critical',
      'high',
      'medium',
      'low',
      'info',
    ])
  })

  it('stays in sync with the known-severity lookup', () => {
    for (const severity of SEVERITY_ORDER) {
      expect(toSeverity(severity)).toBe(severity)
      expect(toSeverity(severity.toUpperCase())).toBe(severity)
    }
    expect(toSeverity('extreme')).toBe('unknown')
  })
})

describe('SEVERITY_LABELS', () => {
  it('labels every severity in SEVERITY_ORDER exactly once', () => {
    expect(Object.keys(SEVERITY_LABELS).sort()).toEqual(
      [...SEVERITY_ORDER].sort()
    )
  })

  it('uses the canonical Chinese labels, with 信息 for info', () => {
    expect(SEVERITY_LABELS).toEqual({
      critical: '严重',
      high: '高危',
      medium: '中危',
      low: '低危',
      info: '信息',
    })
  })
})
