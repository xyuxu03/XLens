import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { clearStoredSession, setStoredSession } from '../auth-session'
import {
  fetchAddDictionaryEntries,
  fetchCreateFingerprint,
  fetchDeleteDictionaryEntries,
  fetchDeleteFingerprints,
  fetchDictionaryEntries,
  fetchDictionaries,
  fetchDownloadNucleiTemplate,
  fetchExportDictionary,
  fetchNucleiSyncStatus,
  fetchNucleiTemplates,
  fetchResetDictionary,
  fetchSetNucleiTemplateEnabled,
  fetchSyncNucleiTemplates,
  fetchUpdateFingerprint,
  importDictionary,
  uploadNucleiTemplates,
} from '../rules'
import { restoreNetworkMock, useNetworkMock } from './network'

describe('Nuclei background sync API', () => {
  beforeEach(() => {
    clearStoredSession()
  })

  afterEach(() => {
    restoreNetworkMock()
    vi.unstubAllGlobals()
    clearStoredSession()
  })

  it('starts a background job and reads its state independently', async () => {
    const calls = useNetworkMock(() => ({ data: null }))

    await fetchSyncNucleiTemplates()
    await fetchSyncNucleiTemplates('https://mirror.example/templates.zip')
    await fetchNucleiSyncStatus()

    expect(calls[0]).toMatchObject({
      url: '/rules/nuclei/sync',
      method: 'post',
      data: undefined,
    })
    expect(calls[1]).toMatchObject({
      url: '/rules/nuclei/sync',
      method: 'post',
      data: { source_url: 'https://mirror.example/templates.zip' },
    })
    expect(calls[2]).toMatchObject({ url: '/rules/nuclei/sync' })
  })

  it('downloads template files through authFetch with the bearer token', async () => {
    setStoredSession({ accessToken: 'rule-token', refreshToken: 'refresh' })
    const fetchMock = vi.fn(async () => new Response(new Blob(['id: test'])))
    vi.stubGlobal('fetch', fetchMock)

    const blob = await fetchDownloadNucleiTemplate('templates/a.yaml')

    expect(await blob.text()).toBe('id: test')
    expect(fetchMock).toHaveBeenCalledTimes(1)
    const [url, init] = fetchMock.mock.calls[0] as unknown as [
      string,
      RequestInit,
    ]
    expect(url).toBe(
      '/api/v1/rules/nuclei/template/download?path=templates%2Fa.yaml'
    )
    expect(new Headers(init.headers).get('Authorization')).toBe(
      'Bearer rule-token'
    )
  })

  it('lists templates with server-side filters and paging', async () => {
    const page: Api.Rules.TemplatePage = {
      items: [],
      total: 0,
      offset: 20,
      limit: 20,
    }
    const calls = useNetworkMock(() => ({ data: page }))

    const result = await fetchNucleiTemplates({
      search: 'cve',
      severity: 'high',
      scope: 'custom',
      enabled: '1',
      include_disabled: '1',
      limit: 20,
      offset: 20,
    })

    expect(calls[0]).toMatchObject({
      url: '/rules/nuclei/templates',
      params: {
        search: 'cve',
        severity: 'high',
        scope: 'custom',
        enabled: '1',
        include_disabled: '1',
        limit: 20,
        offset: 20,
      },
    })
    expect(result).toEqual(page)
  })

  it('toggles templates through the dedicated endpoint', async () => {
    const calls = useNetworkMock(() => ({ data: {} }))

    await fetchSetNucleiTemplateEnabled('custom/a.yaml', false)

    expect(calls[0]).toMatchObject({
      url: '/rules/nuclei/template/toggle',
      method: 'post',
      data: { path: 'custom/a.yaml', enabled: false },
    })
  })

  it('creates and updates fingerprint rules', async () => {
    const calls = useNetworkMock(() => ({ data: {} }))
    const payload: Partial<Api.Rules.Fingerprint> = {
      name: 'ThinkPHP',
      field: 'body',
      pattern: 'ThinkPHP',
      regex: false,
    }

    await fetchCreateFingerprint(payload)
    await fetchUpdateFingerprint('fp/1', payload)

    expect(calls[0]).toMatchObject({
      url: '/rules/fingerprints',
      method: 'post',
      data: payload,
    })
    expect(calls[1]).toMatchObject({
      url: '/rules/fingerprints/fp%2F1',
      method: 'put',
      data: payload,
    })
  })

  it('deletes fingerprints in one batch request', async () => {
    const calls = useNetworkMock(() => ({ data: { deleted: 2 } }))

    const result = await fetchDeleteFingerprints(['fp-1', 'fp-2'])

    expect(calls[0]).toMatchObject({
      url: '/rules/fingerprints/delete',
      method: 'post',
      data: { ids: ['fp-1', 'fp-2'] },
    })
    expect(result).toEqual({ deleted: 2 })
  })

  it('lists dictionary cards with the new contract', async () => {
    const cards: Api.Rules.Dictionary[] = [
      {
        name: 'dir-scan',
        title: '子域名爆破字典',
        description: '内置子域名词根',
        kind: 'entry',
        entries: 1200,
        modified: false,
      },
      {
        name: 'weak-password',
        title: '弱口令字典',
        description: '常见账号与口令',
        kind: 'credential',
        entries: 3000,
        usernames: 1000,
        passwords: 2000,
        modified: true,
      },
    ]
    const calls = useNetworkMock(() => ({ data: { items: cards } }))

    const result = await fetchDictionaries()

    expect(calls[0]).toMatchObject({ url: '/rules/dictionaries' })
    expect(result.items).toEqual(cards)
  })

  it('pages dictionary entries and applies writes', async () => {
    const page: Api.Rules.DictionaryEntriesPage = {
      items: [{ id: 1, value: 'www', kind: 'username' }],
      total: 1,
      offset: 20,
      limit: 20,
      modified: true,
    }
    const calls = useNetworkMock(() => ({ data: page }))

    const entries = await fetchDictionaryEntries({
      name: 'weak-password',
      kind: 'username',
      search: 'ad',
      offset: 20,
      limit: 20,
    })
    await fetchAddDictionaryEntries({
      name: 'weak-password',
      kind: 'username',
      values: ['admin', 'root'],
    })
    await fetchDeleteDictionaryEntries('weak-password', [1, 2, 3])
    await fetchResetDictionary('weak-password')

    expect(calls[0]).toMatchObject({
      url: '/rules/dictionaries/entries',
      params: {
        name: 'weak-password',
        kind: 'username',
        search: 'ad',
        offset: 20,
        limit: 20,
      },
    })
    expect(entries).toEqual(page)
    expect(calls[1]).toMatchObject({
      url: '/rules/dictionaries/entries',
      method: 'post',
      data: {
        name: 'weak-password',
        kind: 'username',
        values: ['admin', 'root'],
      },
    })
    expect(calls[2]).toMatchObject({
      url: '/rules/dictionaries/entries',
      method: 'delete',
      params: { name: 'weak-password', ids: '1,2,3' },
    })
    expect(calls[3]).toMatchObject({
      url: '/rules/dictionaries/reset',
      method: 'post',
      data: { name: 'weak-password' },
    })
  })

  it('imports dictionary TXT through multipart and exports the blob', async () => {
    setStoredSession({ accessToken: 'dict-token', refreshToken: 'refresh' })
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input)
      if (url.includes('/import')) {
        return new Response(JSON.stringify({ added: 2, skipped: 1 }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        })
      }
      return new Response(new Blob(['www\napi']))
    })
    vi.stubGlobal('fetch', fetchMock)

    const file = new File(['www\napi'], 'dict.txt', { type: 'text/plain' })
    const imported = await importDictionary('weak-password', file, 'username')
    const blob = await fetchExportDictionary('weak-password', 'username')

    expect(imported).toEqual({ added: 2, skipped: 1 })
    expect(await blob.text()).toBe('www\napi')

    const [importUrl, importInit] = fetchMock.mock.calls[0] as unknown as [
      string,
      RequestInit,
    ]
    expect(importUrl).toBe('/api/v1/rules/dictionaries/import')
    expect(importInit.body).toBeInstanceOf(FormData)
    const form = importInit.body as FormData
    expect(form.get('name')).toBe('weak-password')
    expect(form.get('kind')).toBe('username')
    expect((form.get('file') as File).name).toBe('dict.txt')

    const [exportUrl] = fetchMock.mock.calls[1] as unknown as [string]
    expect(exportUrl).toBe(
      '/api/v1/rules/dictionaries/export?name=weak-password&kind=username'
    )
  })

  it('uploads multipart files through authFetch without overriding content-type', async () => {
    setStoredSession({ accessToken: 'rule-token', refreshToken: 'refresh' })
    const fetchMock = vi.fn(
      async () =>
        new Response(JSON.stringify({ extracted: 1, total: 1 }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        })
    )
    vi.stubGlobal('fetch', fetchMock)

    const file = new File(['id: test'], 'template.yaml', {
      type: 'application/yaml',
    })
    const result = await uploadNucleiTemplates(file)

    expect(result).toEqual({ extracted: 1, total: 1 })
    const [url, init] = fetchMock.mock.calls[0] as unknown as [
      string,
      RequestInit,
    ]
    expect(url).toBe('/api/v1/rules/nuclei/upload')
    expect(init.body).toBeInstanceOf(FormData)
    const form = init.body as FormData
    expect((form.get('file') as File).name).toBe('template.yaml')
    expect(new Headers(init.headers).get('Content-Type')).toBeNull()
    expect(new Headers(init.headers).get('Authorization')).toBe(
      'Bearer rule-token'
    )
  })
})
