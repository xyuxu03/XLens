import { describe, expect, it } from 'vitest'
import {
  actionStatusMeta,
  formatTokens,
  isActionPending,
  isRunActive,
  runStatusMeta,
} from './utils'

describe('runStatusMeta', () => {
  it('maps run statuses to labels and tones', () => {
    expect(runStatusMeta('running')).toMatchObject({
      label: '运行中',
      tone: 'info',
    })
    expect(runStatusMeta('waiting_approval')).toMatchObject({
      label: '待审批',
      tone: 'warning',
    })
    expect(runStatusMeta('completed')).toMatchObject({
      label: '已完成',
      tone: 'success',
    })
    expect(runStatusMeta('failed')).toMatchObject({
      label: '失败',
      tone: 'destructive',
    })
  })

  it('falls back to the raw status', () => {
    expect(runStatusMeta('unknown')).toMatchObject({
      label: 'unknown',
      tone: 'neutral',
    })
  })
})

describe('actionStatusMeta', () => {
  it('maps action statuses', () => {
    expect(actionStatusMeta('proposed')).toMatchObject({
      label: '待审批',
      tone: 'warning',
    })
    expect(actionStatusMeta('done')).toMatchObject({
      label: '已完成',
      tone: 'success',
    })
    expect(actionStatusMeta('rejected')).toMatchObject({
      label: '已拒绝',
      tone: 'neutral',
    })
  })
})

describe('formatTokens', () => {
  it('compacts token counts', () => {
    expect(formatTokens(999)).toBe('999')
    expect(formatTokens(1500)).toBe('1.5K')
    expect(formatTokens(2_500_000)).toBe('2.5M')
    expect(formatTokens(null)).toBe('—')
  })
})

describe('isRunActive', () => {
  it('treats non-terminal runs as active', () => {
    for (const status of [
      'pending',
      'running',
      'waiting_approval',
      'waiting_action',
    ])
      expect(isRunActive(status)).toBe(true)
    for (const status of ['completed', 'failed', 'cancelled', 'interrupted'])
      expect(isRunActive(status)).toBe(false)
  })
})

describe('isActionPending', () => {
  it('only proposed actions can be approved or rejected', () => {
    expect(isActionPending('proposed')).toBe(true)
    expect(isActionPending('approved')).toBe(false)
    expect(isActionPending('done')).toBe(false)
  })
})
