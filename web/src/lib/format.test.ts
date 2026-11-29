import { describe, expect, it } from 'vitest'
import {
  formatCount,
  formatDateTime,
  formatDuration,
  formatNsDuration,
  progressPercent,
} from './format'

describe('formatDateTime', () => {
  it('formats an RFC3339 timestamp in local time', () => {
    const value = new Date(2026, 10, 29, 8, 5).toISOString()
    expect(formatDateTime(value)).toBe('2026-11-29 08:05')
  })

  it('returns a dash for empty or invalid input', () => {
    expect(formatDateTime()).toBe('—')
    expect(formatDateTime(null)).toBe('—')
    expect(formatDateTime('not-a-date')).toBe('—')
  })
})

describe('formatDuration', () => {
  it('renders hours, minutes and seconds', () => {
    expect(
      formatDuration('2026-11-29T08:00:00.000Z', '2026-11-29T09:02:03.000Z')
    ).toBe('1h 2m 3s')
  })

  it('renders minutes and seconds', () => {
    expect(
      formatDuration('2026-11-29T08:00:00.000Z', '2026-11-29T08:02:03.000Z')
    ).toBe('2m 3s')
  })

  it('renders seconds only', () => {
    expect(
      formatDuration('2026-11-29T08:00:00.000Z', '2026-11-29T08:00:03.000Z')
    ).toBe('3s')
  })

  it('returns a dash when the start is missing or the range is negative', () => {
    expect(formatDuration()).toBe('—')
    expect(
      formatDuration('2026-11-29T09:00:00.000Z', '2026-11-29T08:00:00.000Z')
    ).toBe('—')
  })
})

describe('formatNsDuration', () => {
  it('humanizes nanoseconds', () => {
    expect(formatNsDuration(2_000_000_000)).toBe('2 秒')
    expect(formatNsDuration(120_000_000_000)).toBe('约 2 分钟')
    expect(formatNsDuration(3_600_000_000_000)).toBe('约 1 小时')
  })

  it('returns a dash for zero or missing values', () => {
    expect(formatNsDuration(0)).toBe('—')
    expect(formatNsDuration()).toBe('—')
  })
})

describe('formatCount', () => {
  it('compacts large numbers', () => {
    expect(formatCount(999)).toBe('999')
    expect(formatCount(1_500)).toBe('1.5K')
    expect(formatCount(2_500_000)).toBe('2.50M')
  })

  it('returns a dash for missing values', () => {
    expect(formatCount(null)).toBe('—')
    expect(formatCount(undefined)).toBe('—')
  })
})

describe('progressPercent', () => {
  it('rounds and clamps to 0–100', () => {
    expect(progressPercent(1, 3)).toBe(33)
    expect(progressPercent(5, 5)).toBe(100)
    expect(progressPercent(9, 5)).toBe(100)
    expect(progressPercent(0, 0)).toBe(0)
  })
})
