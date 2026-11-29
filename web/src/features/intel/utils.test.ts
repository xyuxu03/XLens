import { describe, expect, it } from 'vitest'
import { CRON_PRESETS, MONITOR_KIND_LABELS, monitorLabel } from './utils'

function monitor(
  overrides: Partial<Api.Intel.Monitor> = {}
): Api.Intel.Monitor {
  return {
    id: 'im_1',
    seq: 1,
    name: '',
    kind: 'github',
    query: 'example.com',
    cron: '0 3 * * *',
    enabled: true,
    run_count: 0,
    created_at: '2026-11-29T00:00:00Z',
    updated_at: '2026-11-29T00:00:00Z',
    ...overrides,
  }
}

describe('intel utils', () => {
  it('prefers the monitor name, then the query, then the sequence', () => {
    expect(monitorLabel(monitor({ name: '主域名泄露' }))).toBe('主域名泄露')
    expect(monitorLabel(monitor({ name: '  ' }))).toBe('example.com')
    expect(monitorLabel(monitor({ name: '', query: '' }))).toBe('监控 #1')
  })

  it('maps monitor kinds to Chinese labels', () => {
    expect(MONITOR_KIND_LABELS.github).toBe('GitHub 泄露')
    expect(MONITOR_KIND_LABELS.cve).toBe('CVE 漏洞')
  })

  it('keeps cron presets stable for the form', () => {
    expect(CRON_PRESETS).toHaveLength(4)
    expect(CRON_PRESETS.map((preset) => preset.value)).toContain('0 3 * * *')
  })
})
