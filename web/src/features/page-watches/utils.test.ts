import { describe, expect, it } from 'vitest'
import {
  intervalLabel,
  validateWatchForm,
  watchIntervalLabel,
  similarityPercent,
  watchToFormValues,
} from './utils'

const valid = {
  url: 'https://example.com/login',
  kind: 'page' as const,
  enabled: true,
  intervalSeconds: '3600',
  cron: '',
}

describe('页面监控表单校验', () => {
  it('requires an http(s) url', () => {
    expect(validateWatchForm({ ...valid, url: '' })).toMatchObject({
      url: '请填写要监控的 http(s) URL',
    })
    expect(
      validateWatchForm({ ...valid, url: 'ftp://example.com/a' })
    ).toMatchObject({ url: '仅支持 http / https' })
    expect(
      validateWatchForm({ ...valid, url: 'https://user:pass@example.com/' })
    ).toMatchObject({ url: 'URL 不能包含凭据' })
  })

  it('requires interval or cron, mutually exclusive, within bounds', () => {
    expect(
      validateWatchForm({ ...valid, intervalSeconds: '', cron: '' })
    ).toMatchObject({ schedule: '填写抓取间隔或 cron' })
    expect(validateWatchForm({ ...valid, cron: '0 4 * * *' })).toMatchObject({
      schedule: '间隔与 cron 二选一',
    })
    expect(
      validateWatchForm({ ...valid, intervalSeconds: '10' })
    ).toMatchObject({ intervalSeconds: '最短 60 秒' })
    expect(
      validateWatchForm({ ...valid, intervalSeconds: '99999999' })
    ).toMatchObject({ intervalSeconds: '最长 2592000 秒（约 30 天）' })
    expect(
      validateWatchForm({ ...valid, cron: '0 4', intervalSeconds: '' })
    ).toMatchObject({ schedule: 'cron 需要 5 或 6 段' })
  })

  it('accepts a valid form; the API interval unit is seconds everywhere', () => {
    expect(validateWatchForm(valid)).toEqual({})
    // A one-hour watch round-trips as_interval_seconds: 3600_ (seconds), the
    // same unit the create/update requests send. No nanosecond conversion.
    const values = watchToFormValues({
      id: 'pw_1',
      project_id: 'proj_1',
      url: 'https://example.com',
      kind: 'js',
      enabled: false,
      interval_seconds: 3600,
      created_at: '',
      updated_at: '',
    })
    expect(values.intervalSeconds).toBe('3600')
    expect(values.kind).toBe('js')

    // cron-mode watches report 0 → the form leaves the interval empty.
    const cronValues = watchToFormValues({
      id: 'pw_2',
      project_id: 'proj_1',
      url: 'https://example.com/cron',
      kind: 'page',
      enabled: true,
      interval_seconds: 0,
      cron: '0 */6 * * *',
      created_at: '',
      updated_at: '',
    })
    expect(cronValues.intervalSeconds).toBe('')
    expect(cronValues.cron).toBe('0 */6 * * *')
  })
})

describe('页面监控展示-helper', () => {
  it('renders the interval label from plain seconds', () => {
    expect(intervalLabel(3600)).toBe('约 1 小时')
    expect(intervalLabel(5400)).toBe('约 90 分钟')
    expect(intervalLabel(120)).toBe('约 2 分钟')
    expect(intervalLabel(45)).toBe('45 秒')
    expect(intervalLabel(0)).toBe('—')
    expect(intervalLabel(null)).toBe('—')
  })

  it('prefers the cron label when a schedule is set', () => {
    expect(
      watchIntervalLabel({
        interval_seconds: 0,
        cron: '0 */6 * * *',
        url: '',
      } as unknown as Api.PageWatch.Watch)
    ).toBe('cron 0 */6 * * *')
    expect(
      watchIntervalLabel({
        interval_seconds: 60,
        cron: '',
      } as unknown as Api.PageWatch.Watch)
    ).toBe('约 1 分钟')
  })

  it('formats similarity as percent', () => {
    expect(similarityPercent(0.974)).toBe('97.4%')
    expect(similarityPercent(null)).toBe('—')
    expect(similarityPercent(1.5)).toBe('100.0%')
  })
})
