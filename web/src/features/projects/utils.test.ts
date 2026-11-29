import { describe, expect, it } from 'vitest'
import { csvCell, splitScopeText } from './utils'

describe('project scope parsing', () => {
  it('normalizes bare IP addresses to backend CIDR prefixes', () => {
    expect(splitScopeText('example.com\n127.0.0.1\n::1\n10.0.0.0/8')).toEqual({
      scope_domains: ['example.com'],
      scope_cidrs: ['127.0.0.1/32', '::1/128', '10.0.0.0/8'],
    })
  })

  it('supports comma-separated values and ignores empty rows', () => {
    expect(splitScopeText('example.com, example.org,\n')).toEqual({
      scope_domains: ['example.com', 'example.org'],
      scope_cidrs: [],
    })
  })
})

describe('CSV injection protection', () => {
  it('escapes formulas, quotes and control characters', () => {
    expect(csvCell('=HYPERLINK("https://example.com")')).toBe(
      '"\'=HYPERLINK(""https://example.com"")"'
    )
    expect(csvCell('line\nnext')).toBe('"line next"')
  })
})
