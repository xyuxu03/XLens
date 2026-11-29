import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  clearStoredSession,
  getStoredSession,
  setStoredSession,
} from '../auth-session'
import { fetchListScans } from '../scan'
import { headerOf, restoreNetworkMock, useNetworkMock } from './network'

describe('axios 401 refresh', () => {
  beforeEach(() => {
    clearStoredSession()
    setStoredSession({
      accessToken: 'old-token',
      refreshToken: 'refresh-1',
    })
  })

  afterEach(() => {
    restoreNetworkMock()
    vi.unstubAllGlobals()
    clearStoredSession()
  })

  it('shares one refresh across concurrent 401s and replays them', async () => {
    const refreshMock = vi.fn(
      async () =>
        new Response(
          JSON.stringify({ token: 'new-token', refreshToken: 'refresh-2' }),
          { status: 200, headers: { 'Content-Type': 'application/json' } }
        )
    )
    vi.stubGlobal('fetch', refreshMock)

    const calls = useNetworkMock((config) => {
      if (headerOf(config, 'Authorization') === 'Bearer old-token') {
        return { status: 401, data: { error: 'token expired' } }
      }
      return { data: [{ id: 'scan-1' }] }
    })

    const [first, second] = await Promise.all([
      fetchListScans(),
      fetchListScans(),
    ])

    expect(first).toEqual([{ id: 'scan-1' }])
    expect(second).toEqual([{ id: 'scan-1' }])
    expect(refreshMock).toHaveBeenCalledTimes(1)
    expect(calls).toHaveLength(4)
    expect(getStoredSession()).toEqual({
      accessToken: 'new-token',
      refreshToken: 'refresh-2',
    })
  })
})
