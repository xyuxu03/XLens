import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { clearStoredSession } from '../auth-session'
import { fetchScanEventWindow, fetchScanEvents } from '../event'
import {
  fetchBatchScans,
  fetchCreateBatch,
  fetchCreateDiscovery,
  fetchCreateScan,
  fetchExportScanReport,
  fetchGetScanSummary,
  fetchListScansPaged,
  fetchPauseScan,
  fetchScanDiffPaged,
  fetchScanObservations,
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

  it('requests the compact scan list view and keeps with_total', async () => {
    const page: Api.Common.Paginated<Api.Scan.Scan> = {
      items: [],
      total: 0,
      offset: 0,
      limit: 20,
    }
    const calls = useNetworkMock(() => ({ data: page }))
    await fetchListScansPaged({ view: 'compact', limit: 20, offset: 0 })
    expect(calls[0]).toMatchObject({
      url: '/scans',
      params: { view: 'compact', with_total: '1' },
    })
  })

  it('maps includeObservations=false to include_observations=0', async () => {
    const calls = useNetworkMock(() => ({
      data: { scan_id: 'scan-1', assets: [] },
    }))
    await fetchScanResults('scan-1', {
      limit: 20,
      offset: 40,
      withTotal: true,
      includeObservations: false,
    })
    expect(calls[0]).toMatchObject({
      url: '/scans/scan-1/results',
      params: {
        limit: 20,
        offset: 40,
        with_total: '1',
        include_observations: '0',
      },
    })
  })

  it('requests the summary view and normalizes a legacy flat detail', async () => {
    const calls = useNetworkMock(() => ({
      data: {
        id: 'scan-1',
        seq: 12,
        project_id: 'project-1',
        target_set_id: 'target-1',
        name: '旧详情',
        pipeline: 'web',
        status: 'running',
        progress: {
          total_jobs: 2,
          queued: 0,
          leased: 0,
          running: 1,
          done: 1,
          failed: 0,
          cancelled: 0,
          findings: 3,
        },
        targets: ['a.example.com', 'b.example.com', 'c.example.com'],
        created_at: '2026-01-01T00:00:00Z',
        stages: [],
      },
    }))

    const summary = await fetchGetScanSummary('scan-1')

    expect(calls[0]).toMatchObject({
      url: '/scans/scan-1',
      params: { view: 'summary' },
    })
    expect(summary.scan.id).toBe('scan-1')
    expect(summary.scan.name).toBe('旧详情')
    expect(summary.target_count).toBe(3)
    expect(summary.target_preview).toEqual([
      'a.example.com',
      'b.example.com',
      'c.example.com',
    ])
  })

  it('normalizes a summary envelope from a new server', async () => {
    useNetworkMock(() => ({
      data: {
        scan: {
          id: 'scan-1',
          seq: 1,
          project_id: 'project-1',
          target_set_id: 'target-1',
          name: '新详情',
          pipeline: 'web',
          status: 'paused',
          progress: {
            total_jobs: 1,
            queued: 0,
            leased: 0,
            running: 0,
            done: 0,
            failed: 0,
            cancelled: 0,
            findings: 0,
          },
          created_at: '2026-01-01T00:00:00Z',
        },
        stages: [],
        target_count: 501,
        target_preview: ['a', 'b', 'c'],
        allowed_actions: ['view', 'resume', 'cancel'],
      },
    }))

    const summary = await fetchGetScanSummary('1')
    expect(summary.scan.status).toBe('paused')
    expect(summary.target_count).toBe(501)
    expect(summary.allowed_actions).toEqual(['view', 'resume', 'cancel'])
  })

  it('normalizes observation envelope and bare-array responses', async () => {
    const observation: Api.Observation.Observation = {
      id: 'obs-1',
      scan_id: 'scan-1',
      stage_id: 'stage-1',
      capability: 'http',
      subject_type: 'webapp',
      subject_value: 'https://example.com',
      state: 'present',
      observed_at: '2026-01-01T00:00:00Z',
    }
    const calls = useNetworkMock(() => ({
      data: { scan_id: 'scan-1', items: [observation], total: 1 },
    }))
    const envelope = await fetchScanObservations('scan-1', {
      type: 'webapp',
      limit: 50,
      offset: 0,
      withTotal: true,
    })
    expect(calls[0]).toMatchObject({
      url: '/scans/scan-1/observations',
      params: {
        type: 'webapp',
        limit: 50,
        offset: 0,
        with_total: '1',
      },
    })
    expect(envelope.items).toEqual([observation])
    expect(envelope.total).toBe(1)

    restoreNetworkMock()
    useNetworkMock(() => ({ data: [observation] }))
    const bare = await fetchScanObservations('scan-1', {
      limit: 10,
      offset: 20,
    })
    expect(bare.items).toEqual([observation])
    expect(bare.offset).toBe(20)
    expect(bare.limit).toBe(10)
  })

  it('requests an event window with a decimal string cursor', async () => {
    const window: Api.Event.EventWindow = {
      items: [
        {
          seq: '9101',
          scan_id: 'scan-1',
          type: 'scan_completed',
          created_at: '2026-01-01T00:00:00Z',
        },
      ],
      oldest_seq: '9101',
      newest_seq: '9101',
      has_older: true,
      has_newer: false,
    }
    const calls = useNetworkMock(() => ({ data: window }))

    const result = await fetchScanEventWindow('scan-1', {
      limit: 300,
      before: '9102',
    })
    expect(calls[0]).toMatchObject({
      url: '/scans/scan-1/events/window',
      params: { limit: 300, before: '9102' },
    })
    expect(result.items[0]?.seq).toBe('9101')

    await expect(
      fetchScanEventWindow('scan-1', { before: '10', after: '20' })
    ).rejects.toThrow('mutually exclusive')
  })

  it('pages the diff view with aggregate by_type and filters', async () => {
    const page: Api.Scan.ScanDiffPaged = {
      scan_id: 'scan-1',
      since: '2026-01-01T00:00:00Z',
      asset_type: 'webapp',
      total: 30,
      scope_total: 50,
      by_type: { webapp: 30, subdomain: 20 },
      assets: [],
      offset: 20,
      limit: 20,
      included: 0,
      has_more: true,
      truncated: true,
    }
    const calls = useNetworkMock(() => ({ data: page }))
    const result = await fetchScanDiffPaged('scan-1', {
      limit: 20,
      offset: 20,
      type: 'webapp',
    })
    expect(calls[0]).toMatchObject({
      url: '/scans/scan-1/diff',
      params: { view: 'paged', limit: 20, offset: 20, type: 'webapp' },
    })
    expect(result.scope_total).toBe(50)
  })

  it('falls back to the legacy diff and slices/filters client-side', async () => {
    const asset = (id: string, type: Api.Asset.AssetType): Api.Asset.Asset => ({
      id,
      project_id: 'project-1',
      type,
      value: `${type}-${id}`,
      source: 'scan',
      first_seen: '2026-01-01T00:00:00Z',
      last_seen: '2026-01-01T00:00:00Z',
    })
    const legacy: Api.Scan.ScanDiff = {
      scan_id: 'scan-1',
      since: '2026-01-01T00:00:00Z',
      total: 3,
      included: 3,
      truncated: false,
      by_type: { webapp: 2, subdomain: 1 },
      assets: [
        asset('1', 'webapp'),
        asset('2', 'subdomain'),
        asset('3', 'webapp'),
      ],
    }
    const calls = useNetworkMock(() => ({ data: legacy }))
    const result = await fetchScanDiffPaged('scan-1', {
      limit: 20,
      offset: 0,
      type: 'webapp',
    })
    expect(calls[0]).toMatchObject({
      url: '/scans/scan-1/diff',
      params: { view: 'paged', limit: 20, offset: 0, type: 'webapp' },
    })
    expect(result.total).toBe(2)
    expect(result.scope_total).toBe(3)
    expect(result.by_type).toEqual({ webapp: 2, subdomain: 1 })
    expect(result.assets.map((item) => item.id)).toEqual(['1', '3'])
    expect(result.has_more).toBe(false)

    restoreNetworkMock()
    let attempt = 0
    useNetworkMock(() => {
      attempt += 1
      if (attempt === 1) return { status: 404, data: { error: 'not found' } }
      return { data: legacy }
    })
    const fallback = await fetchScanDiffPaged('scan-1', { limit: 1, offset: 1 })
    expect(fallback.assets.map((item) => item.id)).toEqual(['2'])
    expect(fallback.total).toBe(3)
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
