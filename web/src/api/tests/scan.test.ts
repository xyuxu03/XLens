import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { clearStoredSession } from '../auth-session'
import { fetchScanEvents } from '../event'
import {
  fetchBatchScans,
  fetchCreateBatch,
  fetchCreateDiscovery,
  fetchCreateScan,
  fetchExportScanReport,
  fetchListScansPaged,
  fetchPauseScan,
  fetchScanResults,
} from '../scan'
import { restoreNetworkMock, useNetworkMock } from './network'

describe('scan API contracts', () => {
  beforeEach(() => {
    clearStoredSession()
  })

  afterEach(() => {
    restoreNetworkMock()
    clearStoredSession()
    vi.unstubAllGlobals()
  })

  it('posts batch actions without collapsing per-item failures', async () => {
    const response: Api.Scan.BatchScansResponse = {
      succeeded: 1,
      failed: 1,
      items: [
        { id: 'scan-1', ok: true },
        { id: 'scan-2', ok: false, error: 'invalid state' },
      ],
    }
    const calls = useNetworkMock(() => ({ data: response }))

    const result = await fetchBatchScans({
      action: 'pause',
      ids: ['scan-1', 'scan-2'],
      mode: 'drain',
    })

    expect(calls[0]).toMatchObject({
      url: '/scans/batch',
      method: 'post',
      data: { action: 'pause', ids: ['scan-1', 'scan-2'], mode: 'drain' },
    })
    expect(result).toEqual(response)
    expect(result.items[1]?.error).toBe('invalid state')
  })

  it('passes task search and strategy filters to the backend', async () => {
    const page: Api.Common.Paginated<Api.Scan.Scan> = {
      items: [],
      total: 0,
      offset: 100,
      limit: 50,
    }
    const calls = useNetworkMock(() => ({ data: page }))

    const result = await fetchListScansPaged({
      search: 'api.example.com',
      strategy: 'web',
      limit: 50,
      offset: 100,
    })

    expect(calls[0]).toMatchObject({
      url: '/scans',
      params: {
        search: 'api.example.com',
        strategy: 'web',
        limit: 50,
        offset: 100,
        with_total: '1',
      },
    })
    expect(result).toEqual(page)
  })

  it('sends an existing-asset query with vulnerability_scan', async () => {
    const payload: Api.Scan.CreateScanRequest = {
      project_id: 'project-1',
      targets: [],
      pipeline: 'vulnerability_scan',
      asset_query: {
        types: ['url', 'endpoint'],
        status_codes: [200, 301],
        auth_required: true,
        attrs: { title: 'admin' },
        since: '2026-11-03T12:00:00.000Z',
      },
    }
    const response: Api.Scan.CreateScanResult = {
      requires_confirmation: false,
    }
    const calls = useNetworkMock(() => ({ data: response }))

    const result = await fetchCreateScan(payload)

    expect(calls[0]).toMatchObject({
      url: '/scans',
      method: 'post',
      data: payload,
    })
    expect(result).toEqual(response)
  })

  it('surfaces the 202 confirmation preview for a single task', async () => {
    const preview: Api.Scan.CreateScanResult = {
      requires_confirmation: true,
      estimate: {
        targets: 1,
        addresses: 16_777_216,
        prefixes: 1,
        requires_asn: false,
        est_duration: 7_200_000_000_000,
        exceeds: true,
        reasons: ['address budget exceeded'],
      },
    }
    const calls = useNetworkMock(() => ({ status: 202, data: preview }))

    const result = await fetchCreateDiscovery({
      project_id: 'project-1',
      targets: ['10.0.0.0/8'],
      strategy: 'network',
      confirm: false,
    })

    expect(calls[0]).toMatchObject({
      url: '/discoveries',
      method: 'post',
      data: {
        project_id: 'project-1',
        targets: ['10.0.0.0/8'],
        strategy: 'network',
        confirm: false,
      },
    })
    expect(result.requires_confirmation).toBe(true)
    expect(result.estimate?.addresses).toBe(16_777_216)
  })

  it('surfaces per-target estimates for a 202 batch preview', async () => {
    const view: Api.Scan.BatchView = {
      scans: [],
      requires_confirmation: true,
      estimates: {
        'a.example.com': {
          requires_confirmation: true,
          estimate: {
            targets: 1,
            addresses: 1,
            prefixes: 0,
            requires_asn: false,
            est_duration: 1_000_000_000,
            exceeds: true,
          },
        },
      },
    }
    const calls = useNetworkMock(() => ({ status: 202, data: view }))

    const result = await fetchCreateBatch({
      project_id: 'project-1',
      targets: ['a.example.com', 'b.example.com'],
      strategy: 'subdomain',
      confirm: false,
    })

    expect(calls[0]).toMatchObject({
      url: '/batches',
      method: 'post',
      data: {
        project_id: 'project-1',
        targets: ['a.example.com', 'b.example.com'],
        strategy: 'subdomain',
        confirm: false,
      },
    })
    expect(result.requires_confirmation).toBe(true)
    expect(Object.keys(result.estimates ?? {})).toEqual(['a.example.com'])
  })

  it('sends a drain mode when pausing', async () => {
    const calls = useNetworkMock(() => ({ data: { status: 'pausing' } }))

    await fetchPauseScan('scan-1', 'drain')

    expect(calls[0]).toMatchObject({
      url: '/scans/scan-1/pause',
      method: 'post',
      data: { mode: 'drain' },
    })
  })

  it('replays scan events with a since cursor and limit', async () => {
    const events: Api.Event.ScanEvent[] = [
      {
        seq: 11,
        scan_id: 'scan-1',
        type: 'stage_started',
        payload: { stage: 'http' },
        created_at: '2026-11-29T08:00:00Z',
      },
    ]
    const calls = useNetworkMock(() => ({ data: events }))

    const result = await fetchScanEvents('scan-1', 10, 300)

    expect(calls[0]).toMatchObject({
      url: '/scans/scan-1/events',
      params: { since: 10, limit: 300 },
    })
    expect(result).toEqual(events)
  })

  it('pages scan results with a type filter and with_total', async () => {
    const results: Api.Scan.ScanResults = {
      scan_id: 'scan-1',
      assets: [],
      observations: [],
      asset_type: 'webapp',
      total: 0,
      offset: 40,
      limit: 20,
    }
    const calls = useNetworkMock(() => ({ data: results }))

    await fetchScanResults('scan-1', {
      type: 'webapp',
      limit: 20,
      offset: 40,
      withTotal: true,
    })

    expect(calls[0]).toMatchObject({
      url: '/scans/scan-1/results',
      params: { type: 'webapp', limit: 20, offset: 40, with_total: '1' },
    })
  })

  it('downloads the report as a Blob through authFetch', async () => {
    const fetchMock = vi.fn(
      async (_input: RequestInfo | URL, _init?: RequestInit) =>
        new Response(new Blob(['# report'], { type: 'text/markdown' }), {
          status: 200,
        })
    )
    vi.stubGlobal('fetch', fetchMock)

    const blob = await fetchExportScanReport('scan-1', 'md')

    expect(blob).toBeInstanceOf(Blob)
    expect(fetchMock).toHaveBeenCalledTimes(1)
    expect(String(fetchMock.mock.calls[0]?.[0])).toContain(
      '/scans/scan-1/report?format=md'
    )
  })
})
