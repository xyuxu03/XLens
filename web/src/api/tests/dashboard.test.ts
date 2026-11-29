import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { clearStoredSession } from '../auth-session'
import {
  fetchDashboardLatestEvents,
  fetchDashboardOverview,
  fetchDashboardRecentEvents,
} from '../dashboard'
import { restoreNetworkMock, useNetworkMock } from './network'

describe('dashboard API contracts', () => {
  beforeEach(() => {
    clearStoredSession()
  })

  afterEach(() => {
    restoreNetworkMock()
    clearStoredSession()
  })

  it('requests the overview with project and trend window', async () => {
    const overview: Api.Dashboard.Overview = {
      days: 30,
      asset_counts: {},
      scan_status_counts: {},
      severity_counts: {},
      technology_top5: [],
      asset_trend: [],
      scan_trend: [],
      recent_scans: [],
    }
    const calls = useNetworkMock(() => ({ data: overview }))

    const result = await fetchDashboardOverview({
      project_id: 'project-1',
      days: 30,
    })

    expect(calls[0]).toMatchObject({
      url: '/dashboard/overview',
      params: { project_id: 'project-1', days: 30 },
    })
    expect(result).toEqual(overview)
  })

  it('reads newest-first events with a before cursor', async () => {
    const calls = useNetworkMock(() => ({ data: [] }))

    await fetchDashboardRecentEvents({ before_seq: 100, limit: 20 })

    expect(calls[0]).toMatchObject({
      url: '/events',
      params: { before_seq: 100, limit: 20 },
    })
  })

  it('reads oldest-first events with a since cursor', async () => {
    const calls = useNetworkMock(() => ({ data: [] }))

    await fetchDashboardLatestEvents({ since_seq: 10, limit: 50 })

    expect(calls[0]).toMatchObject({
      url: '/events',
      params: { since_seq: 10, limit: 50 },
    })
  })
})
