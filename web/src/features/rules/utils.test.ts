import { describe, expect, it } from 'vitest'
import {
  fingerprintFieldLabel,
  parseTags,
  templateFilename,
  FINGERPRINT_FIELDS,
} from './utils'

describe('templateFilename', () => {
  it('uses the base name and strips the xray- prefix', () => {
    expect(templateFilename('custom/xray-cve-2024.yaml', 'id')).toBe(
      'cve-2024.yaml'
    )
    expect(templateFilename('a/b/template.yaml', 'id')).toBe('template.yaml')
  })

  it('falls back to the template id when the path has no base', () => {
    expect(templateFilename('', 'my-template')).toBe('my-template.yaml')
  })
})

describe('parseTags', () => {
  it('splits on commas/whitespace and deduplicates', () => {
    expect(parseTags('cve, exposure  unauth，cve')).toEqual([
      'cve',
      'exposure',
      'unauth',
    ])
    expect(parseTags('   ')).toEqual([])
  })
})

describe('fingerprintFieldLabel', () => {
  it('maps known fields and falls back to the raw value', () => {
    expect(fingerprintFieldLabel('body')).toBe('响应体 body')
    expect(fingerprintFieldLabel('server')).toBe('Server 头')
    expect(fingerprintFieldLabel('unknown')).toBe('unknown')
  })

  it('covers every supported field exactly once', () => {
    const values = FINGERPRINT_FIELDS.map((item) => item.value)
    expect(new Set(values).size).toBe(values.length)
    expect(values).toContain('favicon')
  })
})
