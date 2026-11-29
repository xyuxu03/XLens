import { describe, expect, it } from 'vitest'
import {
  changeTypeMeta,
  fromDateTimeLocal,
  parseTargetsText,
  scheduleRuleLabel,
  toDateTimeLocal,
} from './utils'

function makeSchedule(
  overrides: Partial<Api.Schedule.Schedule>
): Api.Schedule.Schedule {
  return {
    id: 'schedule-1',
    seq: 1,
    name: '每日侦察',
    project_id: 'project-1',
    preset: 'normal',
    targets: ['example.com'],
    kind: 'cron',
    enabled: true,
    created_at: '2026-11-29T00:00:00Z',
    updated_at: '2026-11-29T00:00:00Z',
    run_count: 0,
    ...overrides,
  }
}

describe('parseTargetsText', () => {
  it('splits on newlines/commas, trims and deduplicates', () => {
    expect(
      parseTargetsText('example.com\n API.example.com , example.com')
    ).toEqual(['example.com', 'API.example.com'])
    expect(parseTargetsText(' \n ')).toEqual([])
  })
})

describe('scheduleRuleLabel', () => {
  it('uses run_at for once schedules and cron otherwise', () => {
    expect(
      scheduleRuleLabel(
        makeSchedule({ kind: 'once', run_at: '2026-11-30T03:00:00Z' })
      )
    ).toBe('2026-11-30T03:00:00Z')
    expect(scheduleRuleLabel(makeSchedule({ cron: '0 3 * * *' }))).toBe(
      '0 3 * * *'
    )
    expect(scheduleRuleLabel(makeSchedule({ cron: undefined }))).toBe('—')
  })
})

describe('datetime-local conversion', () => {
  it('round-trips an ISO timestamp through the local input format', () => {
    const iso = new Date(2026, 10, 30, 3, 5).toISOString()
    const local = toDateTimeLocal(iso)
    expect(local).toBe('2026-11-30T03:05')
    expect(fromDateTimeLocal(local)).toBe(iso)
  })

  it('handles empty and invalid values', () => {
    expect(toDateTimeLocal(undefined)).toBe('')
    expect(toDateTimeLocal('not-a-date')).toBe('')
    expect(fromDateTimeLocal('')).toBeUndefined()
    expect(fromDateTimeLocal('not-a-date')).toBeUndefined()
  })
})

describe('changeTypeMeta', () => {
  it('maps change types and falls back to the raw value', () => {
    expect(changeTypeMeta('new')).toMatchObject({
      label: '新增',
      tone: 'success',
    })
    expect(changeTypeMeta('removed')).toMatchObject({
      label: '消失',
      tone: 'destructive',
    })
    expect(changeTypeMeta('unknown')).toMatchObject({
      label: 'unknown',
      tone: 'neutral',
    })
  })
})
