import { describe, expect, it } from 'vitest'
import {
  SCAN_MORE_STATUSES,
  actionsForScan,
  executionLabel,
  isScanActive,
  isTerminalStatus,
  lifecycleActionsFor,
  lifecycleActionsForScan,
  parseTargets,
  scanAllowsAction,
  scanDisplayName,
  scanStatusLabel,
  scanStatusMeta,
  scanTargetCount,
  scanTargetPreview,
  shortScanId,
  targetPreviewSummary,
  targetSummary,
} from './utils'

describe('parseTargets', () => {
  it('splits on newlines and commas and trims whitespace', () => {
    expect(parseTargets('example.com\n api.example.com , 1.2.3.0/24 ')).toEqual(
      ['example.com', 'api.example.com', '1.2.3.0/24']
    )
  })

  it('drops empty entries and deduplicates case-insensitively', () => {
    expect(parseTargets('Example.com\n\nexample.com\n,')).toEqual([
      'Example.com',
    ])
  })
})

describe('targetSummary', () => {
  it('shows the first targets and a remaining counter', () => {
    expect(targetSummary(['a', 'b', 'c'], 2)).toBe('a、b +1')
    expect(targetSummary(['a'], 2)).toBe('a')
    expect(targetSummary([], 2)).toBe('—')
    expect(targetSummary(undefined)).toBe('—')
  })
})

describe('executionLabel', () => {
  it('describes single and split execution', () => {
    expect(executionLabel(1)).toBe('合并为一个任务')
    expect(executionLabel(3)).toBe('按目标拆分为 3 个任务')
  })
})

describe('lifecycleActionsFor', () => {
  it('returns only actions allowed by the status machine for all eight states', () => {
    expect(lifecycleActionsFor('pending')).toEqual(['cancel'])
    expect(lifecycleActionsFor('running')).toEqual(['pause', 'cancel'])
    expect(lifecycleActionsFor('pausing')).toEqual(['cancel'])
    expect(lifecycleActionsFor('paused')).toEqual(['resume', 'cancel'])
    expect(lifecycleActionsFor('cancelling')).toEqual([])
    expect(lifecycleActionsFor('completed')).toEqual([])
    expect(lifecycleActionsFor('failed')).toEqual(['retry'])
    expect(lifecycleActionsFor('cancelled')).toEqual([])
    // Unknown status is a safe read-only view.
    expect(lifecycleActionsFor('weird_state')).toEqual([])
  })
})

describe('actionsForScan', () => {
  it('prefers backend allowed_actions and filters unknown entries', () => {
    const actions = actionsForScan(
      {
        status: 'running',
        allowed_actions: ['view', 'results', 'cancel', 'made_up', 'pause'],
      },
      true
    )
    expect(actions).toEqual(['view', 'results', 'cancel', 'pause'])
    expect(
      lifecycleActionsForScan({
        status: 'running',
        allowed_actions: ['view', 'cancel', 'pause'],
      })
    ).toEqual(['pause', 'cancel'])
    expect(
      scanAllowsAction(
        {
          status: 'completed',
          allowed_actions: ['view', 'restart'],
        },
        'delete'
      )
    ).toBe(false)
  })

  it('filters mutating actions for read-only callers even with backend hints', () => {
    expect(
      actionsForScan(
        { status: 'running', allowed_actions: ['view', 'pause', 'cancel'] },
        false
      )
    ).toEqual(['view'])
  })

  it('falls back to the local matrix when allowed_actions is absent', () => {
    expect(actionsForScan({ status: 'completed' })).toEqual([
      'view',
      'report',
      'results',
      'diff',
      'events',
      'restart',
      'delete',
    ])
    expect(actionsForScan({ status: 'paused' })).toEqual([
      'view',
      'report',
      'results',
      'diff',
      'events',
      'resume',
      'cancel',
    ])
    expect(actionsForScan({ status: 'cancelling' })).toEqual([
      'view',
      'report',
      'results',
      'diff',
      'events',
    ])
    expect(
      actionsForScan({ status: 'weird_state' as Api.Scan.ScanStatus })
    ).toEqual(['view', 'report', 'results', 'diff', 'events'])
    expect(actionsForScan({ status: 'running' }, false)).toEqual([
      'view',
      'report',
      'results',
      'diff',
      'events',
    ])
  })
})

describe('status helpers', () => {
  it('classifies active and terminal statuses', () => {
    for (const status of ['pending', 'running', 'pausing', 'cancelling'])
      expect(isScanActive(status)).toBe(true)
    for (const status of [
      'paused',
      'completed',
      'failed',
      'cancelled',
      'weird_state',
    ])
      expect(isScanActive(status)).toBe(false)

    for (const status of ['completed', 'failed', 'cancelled'])
      expect(isTerminalStatus(status)).toBe(true)
    for (const status of [
      'pending',
      'running',
      'pausing',
      'paused',
      'cancelling',
      'weird_state',
    ])
      expect(isTerminalStatus(status)).toBe(false)
  })

  it('exposes labels for the extra statuses and a safe unknown hint', () => {
    expect(SCAN_MORE_STATUSES.map((item) => item.value)).toEqual([
      'pausing',
      'paused',
      'cancelling',
      'cancelled',
    ])
    expect(scanStatusLabel('paused')).toBe('已暂停')
    expect(scanStatusLabel('cancelling')).toBe('终止请求已受理')
    expect(scanStatusMeta('weird_state').known).toBe(false)
    expect(scanStatusMeta('weird_state').hint).toContain('只读')
  })
})

describe('target helpers', () => {
  it('uses compact counts and previews without treating the loaded page as total', () => {
    expect(scanTargetCount({ target_count: 501, targets: ['a', 'b'] })).toBe(
      501
    )
    expect(scanTargetCount({ targets: ['a', 'b'] })).toBe(2)
    expect(
      scanTargetPreview(
        { target_preview: ['a', 'b', 'c'], targets: ['x', 'y'] },
        2
      )
    ).toEqual(['a', 'b'])
    expect(targetPreviewSummary(['a', 'b', 'c'], 501, 3)).toBe('a、b、c +498')
    expect(targetPreviewSummary([], 501)).toBe('共 501 个目标')
  })
})

describe('scanDisplayName', () => {
  it('prefers the task name, then the strategy title, then the sequence', () => {
    expect(
      scanDisplayName({ name: ' 外部暴露面 ', pipeline: 'web', seq: 3 })
    ).toBe('外部暴露面')
    expect(
      scanDisplayName({ pipeline: 'web', seq: 3 }, { web: 'Web 资产发现' })
    ).toBe('Web 资产发现 #3')
    expect(scanDisplayName({ pipeline: 'web', seq: 3 })).toBe('web #3')
  })
})

describe('shortScanId', () => {
  it('strips the scan_ prefix and truncates', () => {
    expect(shortScanId('scan_97941f45-b26a')).toBe('97941f45')
    expect(shortScanId(null)).toBe('—')
  })
})
