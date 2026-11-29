import { describe, expect, it } from 'vitest'
import {
  buildAssetQuery,
  buildAssetSelectionQuery,
  dimensionByKey,
  dimensionCount,
  dimensionIsScannable,
  profileKindForAssetType,
} from './utils'

describe('dimensionByKey', () => {
  it('resolves known dimensions and falls back to the first one', () => {
    expect(dimensionByKey('endpoint').label).toBe('端点 / API')
    expect(dimensionByKey('missing').key).toBe('site')
    expect(dimensionByKey(undefined).key).toBe('site')
  })
})

describe('dimensionCount', () => {
  it('sums the backend types merged into a dimension', () => {
    const subdomain = dimensionByKey('subdomain')
    expect(dimensionCount({ subdomain: 3, domain: 2 }, subdomain)).toBe(5)
    expect(dimensionCount(undefined, subdomain)).toBe(0)
  })

  it('uses the independent source count for WIH', () => {
    const wih = dimensionByKey('wih')
    expect(dimensionCount({ subdomain: 9, 'dimension:wih': 2 }, wih)).toBe(2)
    expect(dimensionCount({ subdomain: 9 }, wih)).toBe(0)
  })
})

describe('buildAssetQuery', () => {
  it('joins merged types and maps dimension filters to attr params', () => {
    const query = buildAssetQuery({
      dimension: dimensionByKey('endpoint'),
      projectId: 'project-1',
      search: '  /api ',
      filters: { method: 'GET', status_code: '403', auth_required: 'true' },
      limit: 20,
      offset: 40,
    })

    expect(query).toMatchObject({
      project_id: 'project-1',
      type: 'endpoint',
      search: '/api',
      status_code: '403',
      auth_required: 'true',
      attr_method: 'GET',
      limit: 20,
      offset: 40,
    })
  })

  it('only applies severity and include_suppressed to the vulnerability dimension', () => {
    const vulnerability = buildAssetQuery({
      dimension: dimensionByKey('vulnerability'),
      severity: 'critical,high',
      includeSuppressed: true,
      filters: { template_id: 'CVE-2024-1' },
      limit: 20,
      offset: 0,
    })
    expect(vulnerability).toMatchObject({
      type: 'vulnerability',
      severity: 'critical,high',
      include_suppressed: '1',
      attr_template_id: 'CVE-2024-1',
    })

    const site = buildAssetQuery({
      dimension: dimensionByKey('site'),
      severity: 'critical',
      includeSuppressed: true,
      limit: 20,
      offset: 0,
    })
    expect(site.severity).toBeUndefined()
    expect(site.include_suppressed).toBeUndefined()
  })

  it('applies the fixed source for WIH', () => {
    const query = buildAssetQuery({
      dimension: dimensionByKey('wih'),
      limit: 20,
      offset: 0,
    })
    expect(query.source).toBe('js_domain')
    expect(query.type).toBe('subdomain,domain')
  })

  it('omits empty filters and blank search', () => {
    const query = buildAssetQuery({
      dimension: dimensionByKey('site'),
      search: '   ',
      filters: { title: '  ' },
      limit: 20,
      offset: 0,
    })
    expect(query.search).toBeUndefined()
    expect(query.attr_title).toBeUndefined()
  })
})

describe('buildAssetSelectionQuery', () => {
  it('builds a strongly typed scan asset query', () => {
    const query = buildAssetSelectionQuery({
      dimension: dimensionByKey('endpoint'),
      search: ' /api ',
      severity: 'high',
      since: '7d',
      filters: {
        method: 'GET',
        status_code: '200,403',
        auth_required: 'true',
      },
    })

    expect(query).toMatchObject({
      types: ['endpoint'],
      search: '/api',
      attrs: { method: 'GET' },
      status_codes: [200, 403],
      auth_required: true,
      since: '7d',
    })
    expect(query.severity).toBeUndefined()
  })

  it('applies severity and source only where the dimension defines them', () => {
    const wih = buildAssetSelectionQuery({
      dimension: dimensionByKey('wih'),
      severity: 'critical',
    })
    expect(wih.source).toBe('js_domain')
    expect(wih.severity).toBeUndefined()

    const vuln = buildAssetSelectionQuery({
      dimension: dimensionByKey('vulnerability'),
      severity: 'critical,high',
    })
    expect(vuln.severity).toBe('critical,high')
  })
})

describe('profileKindForAssetType', () => {
  it('maps asset types to the closest profile kind', () => {
    expect(profileKindForAssetType('ip')).toBe('ip')
    expect(profileKindForAssetType('cidr')).toBe('cidr')
    expect(profileKindForAssetType('webapp')).toBe('webapp')
    expect(profileKindForAssetType('port')).toBe('service')
    expect(profileKindForAssetType('subdomain')).toBe('domain')
  })
})

describe('dimensionIsScannable', () => {
  it('only allows risk-cruise on scannable dimensions', () => {
    expect(dimensionIsScannable(dimensionByKey('site'))).toBe(true)
    expect(dimensionIsScannable(dimensionByKey('vulnerability'))).toBe(true)
    expect(dimensionIsScannable(dimensionByKey('certificate'))).toBe(false)
  })
})
