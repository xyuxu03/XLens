import { describe, expect, it } from 'vitest'
import {
  executionLabel,
  isScanActive,
  isTerminalStatus,
  lifecycleActionsFor,
  parseTargets,
  scanDisplayName,
  shortScanId,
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
  it('returns only actions allowed by the status machine', () => {
    expect(lifecycleActionsFor('running')).toEqual(['pause', 'cancel'])
    expect(lifecycleActionsFor('pending')).toEqual(['pause', 'cancel'])
    expect(lifecycleActionsFor('paused')).toEqual(['resume', 'cancel'])
    expect(lifecycleActionsFor('failed')).toEqual(['retry'])
    expect(lifecycleActionsFor('completed')).toEqual([])
    expect(lifecycleActionsFor('cancelled')).toEqual([])
  })
})

describe('status helpers', () => {
  it('classifies active and terminal statuses', () => {
    for (const status of ['pending', 'running', 'pausing', 'cancelling'])
      expect(isScanActive(status)).toBe(true)
    for (const status of ['completed', 'failed', 'cancelled', 'paused'])
      expect(isScanActive(status)).toBe(false)

    expect(isTerminalStatus('completed')).toBe(true)
    expect(isTerminalStatus('running')).toBe(false)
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
