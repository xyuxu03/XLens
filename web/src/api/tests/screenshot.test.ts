import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { clearStoredSession } from '../auth-session'
import { fetchAssetScreenshot, fetchCaptureScreenshot } from '../screenshot'
import { restoreNetworkMock, useNetworkMock } from './network'

describe('screenshot API contracts', () => {
  beforeEach(() => {
    clearStoredSession()
  })

  afterEach(() => {
    restoreNetworkMock()
    clearStoredSession()
    vi.unstubAllGlobals()
  })

  it('posts the capture payload', async () => {
    const calls = useNetworkMock(() => ({
      data: { asset_id: 'asset-1', url: 'http://example.com', created_at: '' },
    }))

    await fetchCaptureScreenshot('project-1', 'asset-1', true)

    expect(calls[0]).toMatchObject({
      url: '/screenshots',
      method: 'post',
      data: {
        project_id: 'project-1',
        asset_id: 'asset-1',
        full_page: true,
      },
    })
  })

  it('returns an empty blob when the asset has no screenshot (204)', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(
        async (_input: RequestInfo | URL, _init?: RequestInit) =>
          new Response(null, { status: 204 })
      )
    )

    const blob = await fetchAssetScreenshot('asset-1')
    expect(blob.size).toBe(0)
  })
})
