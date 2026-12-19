import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { clearStoredSession } from '../auth-session'
import { fetchProjectScanCounts } from '../project'
import { fetchScanStatusCounts } from '../scan'
import { restoreNetworkMock, useNetworkMock } from './network'

describe('aggregated count API contracts', () => {
  beforeEach(() => {
    clearStoredSession()
  })

  afterEach(() => {
    restoreNetworkMock()
    clearStoredSession()
  })

  it('fetches project scan counts once and forwards the abort signal', async () => {
    const counts: Api.Project.ScanCounts = { 'project-1': 4, 'project-2': 0 }
    const calls = useNetworkMock(() => ({ data: counts }))
    const controller = new AbortController()

    const result = await fetchProjectScanCounts({ signal: controller.signal })

    expect(calls[0]).toMatchObject({ url: '/projects/scan-counts' })
    expect(calls[0]?.signal).toBe(controller.signal)
    expect(result).toEqual(counts)
  })

  it('scopes status counts to a project', async () => {
    const counts: Api.Scan.StatusCounts = {
      all: 9,
      running: 2,
      pending: 1,
      completed: 5,
      failed: 1,
      paused: 0,
      cancelled: 0,
    }
    const calls = useNetworkMock(() => ({ data: counts }))

    const result = await fetchScanStatusCounts('project-1')

    expect(calls[0]).toMatchObject({
      url: '/scans/status-counts',
      params: { project_id: 'project-1' },
    })
    expect(result).toEqual(counts)
  })

  it('omits project_id for the global status counts', async () => {
    const calls = useNetworkMock(() => ({ data: { all: 3 } }))

    await fetchScanStatusCounts()

    expect(calls[0]).toMatchObject({ url: '/scans/status-counts' })
    expect(calls[0]?.params).toBeUndefined()
  })
})
