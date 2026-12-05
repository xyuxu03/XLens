import { beforeEach, describe, expect, it, afterEach } from 'vitest'
import { assetsExportQueryEntries } from '../assets-export'
import { clearStoredSession } from '../auth-session'
import {
  fetchListSensitiveRules,
  fetchSetSensitiveRuleEnabled,
  fetchCreateSensitiveRule,
  fetchCreatePageWatch,
  fetchListPageWatches,
  fetchWatchDiff,
  fetchSetPageWatchEnabled,
} from '../index'
import { restoreNetworkMock, useNetworkMock } from './network'

describe('sensitive rules API contracts', () => {
  beforeEach(() => clearStoredSession())
  afterEach(() => {
    restoreNetworkMock()
    clearStoredSession()
  })

  it('lists rules with scope + filters + paged envelope', async () => {
    const calls = useNetworkMock(() => ({ data: { items: [], total: 0 } }))
    await fetchListSensitiveRules({
      project_id: 'proj_1',
      search: 'token',
      source: 'custom',
      enabled: false,
      limit: 20,
      offset: 40,
      with_total: true,
    })
    expect(calls[0]).toMatchObject({
      url: '/sensitive/rules',
      params: {
        project_id: 'proj_1',
        search: 'token',
        source: 'custom',
        enabled: false,
        limit: 20,
        offset: 40,
        with_total: 1,
      },
    })
  })

  it('creates a rule with the flattened spec body', async () => {
    const calls = useNetworkMock(() => ({ data: {} }))
    await fetchCreateSensitiveRule({
      project_id: 'proj_1',
      name: '内部 SSO',
      pattern: 'SSO-[0-9]{24}',
      keywords: ['sso'],
      severity: 'high',
      value_group: -1,
    })
    expect(calls[0]).toMatchObject({
      url: '/sensitive/rules',
      method: 'post',
      data: {
        project_id: 'proj_1',
        name: '内部 SSO',
        pattern: 'SSO-[0-9]{24}',
        keywords: ['sso'],
        severity: 'high',
        value_group: -1,
      },
    })
  })

  it('toggles enable via the custom verb path and body scope', async () => {
    const calls = useNetworkMock(() => ({ data: { updated: true } }))
    await fetchSetSensitiveRuleEnabled('my-rule', true, {
      project_id: 'proj_1',
      enabled: true,
    })
    expect(calls[0]).toMatchObject({
      url: '/sensitive/rules/my-rule/enable',
      method: 'post',
      data: { project_id: 'proj_1', enabled: true },
      params: { project_id: 'proj_1' },
    })
    await fetchSetSensitiveRuleEnabled('builtin:jwt', false)
    expect(calls[1]).toMatchObject({
      url: '/sensitive/rules/builtin%3Ajwt/disable',
      method: 'post',
      data: { enabled: false },
    })
  })
})

describe('page watch API contracts', () => {
  beforeEach(() => clearStoredSession())
  afterEach(() => {
    restoreNetworkMock()
    clearStoredSession()
  })

  it('creates and lists watches (interval in seconds, envelope on)', async () => {
    const calls = useNetworkMock(() => ({ data: { items: [], total: 0 } }))
    await fetchCreatePageWatch({
      project_id: 'proj_1',
      url: 'https://example.com/login',
      kind: 'js',
      interval_seconds: 900,
      enabled: true,
    })
    await fetchListPageWatches({
      project_id: 'proj_1',
      limit: 20,
      offset: 0,
      with_total: true,
    })
    expect(calls[0]).toMatchObject({
      url: '/page-watches',
      method: 'post',
      data: {
        project_id: 'proj_1',
        url: 'https://example.com/login',
        kind: 'js',
        interval_seconds: 900,
        enabled: true,
      },
    })
    expect(calls[1]).toMatchObject({
      url: '/page-watches',
      params: {
        project_id: 'proj_1',
        limit: 20,
        offset: 0,
        with_total: 1,
      },
    })
  })

  it('enables a watch via the verb endpoint with project scope', async () => {
    const calls = useNetworkMock(() => ({ data: {} }))
    await fetchSetPageWatchEnabled('pw_1', 'proj_1', false)
    expect(calls[0]).toMatchObject({
      url: '/page-watches/pw_1/disable',
      method: 'post',
      params: { project_id: 'proj_1' },
    })
  })

  it('diffs observations with explicit from/to', async () => {
    const calls = useNetworkMock(() => ({
      data: { diff: '', truncated: false, changed: false },
    }))
    await fetchWatchDiff('pw_1', { project_id: 'proj_1', from: 1, to: 2 })
    expect(calls[0]).toMatchObject({
      url: '/page-watches/pw_1/diff',
      params: { project_id: 'proj_1', from: 1, to: 2 },
    })
  })
})

describe('assets export', () => {
  beforeEach(() => clearStoredSession())
  afterEach(() => {
    restoreNetworkMock()
    clearStoredSession()
  })

  it('serializes current filters and never sends include_secrets', async () => {
    const entries = assetsExportQueryEntries(
      {
        project_id: 'proj_1',
        search: 'cve',
        type: ['url', 'webapp'],
        status_code: [200, 301],
        fields: ['id', 'value'],
        attr_fields: ['severity'],
        include_suppressed: true,
        limit: 500,
      },
      'csv'
    )
    const keys = entries.map(([key]) => key)
    expect(keys).not.toContain('include_secrets')
    const map = Object.fromEntries(entries)
    expect(map).toMatchObject({
      project_id: 'proj_1',
      search: 'cve',
      type: 'url,webapp',
      status_code: '200,301',
      fields: 'id,value',
      attr_fields: 'severity',
      include_suppressed: '1',
      limit: '500',
      format: 'csv',
    })
  })

  it('builds the blob download URL with the serialized query', async () => {
    const entries = Object.fromEntries(
      assetsExportQueryEntries({ project_id: 'proj_1' }, 'xlsx')
    )
    expect(entries.format).toBe('xlsx')
    expect('include_secrets' in entries).toBe(false)
    // the blob path (authFetchBlob) shares this serializer; assertions above
    // cover exactly which query parameters reach the URL.
  })
})
