import { describe, expect, it } from 'vitest'
import {
  assetTabForType,
  assetTypeLabel,
  formatBytes,
  formatUptime,
  shortDay,
  sumValues,
} from './utils'

describe('formatBytes', () => {
  it('formats bytes with 1024-based units', () => {
    expect(formatBytes(512 * 1024)).toBe('0.5 MB')
    expect(formatBytes(201.5 * 1024 ** 2)).toBe('201.5 MB')
    expect(formatBytes(915.4 * 1024 ** 3)).toBe('915.4 GB')
    expect(formatBytes(2.5 * 1024 ** 4)).toBe('2.5 TB')
  })

  it('returns a dash for missing values', () => {
    expect(formatBytes()).toBe('—')
    expect(formatBytes(null)).toBe('—')
  })
})

describe('formatUptime', () => {
  it('formats days, hours and minutes', () => {
    expect(formatUptime(3 * 3600 + 29 * 60)).toBe('3 小时 29 分')
    expect(formatUptime(2 * 86400 + 5 * 3600)).toBe('2 天 5 小时')
    expect(formatUptime(90)).toBe('1 分')
    expect(formatUptime(0)).toBe('—')
  })
})

describe('sumValues', () => {
  it('sums record values and handles empty input', () => {
    expect(sumValues({ webapp: 6, url: 6, endpoint: 6 })).toBe(18)
    expect(sumValues(undefined)).toBe(0)
    expect(sumValues({})).toBe(0)
  })
})

describe('assetTabForType', () => {
  it('maps domain to the subdomain dimension', () => {
    expect(assetTabForType('domain')).toBe('subdomain')
    expect(assetTabForType('endpoint')).toBe('endpoint')
  })
})

describe('assetTypeLabel', () => {
  it('returns Chinese labels with a raw fallback', () => {
    expect(assetTypeLabel('webapp')).toBe('站点')
    expect(assetTypeLabel('unknown_type')).toBe('unknown_type')
  })
})

describe('shortDay', () => {
  it('keeps MM-DD', () => {
    expect(shortDay('2026-11-29')).toBe('11-29')
  })
})
