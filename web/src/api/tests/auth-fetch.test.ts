import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

function jsonResponse(data: unknown, status = 200) {
  return new Response(JSON.stringify(data), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

async function loadModules() {
  vi.resetModules()
  const session = await import('../auth-session')
  const { authFetch } = await import('../auth-fetch')
  return { session, authFetch }
}

describe('authFetch 401 handling', () => {
  beforeEach(() => {
    localStorage.clear()
  })

  afterEach(() => {
    vi.unstubAllGlobals()
    localStorage.clear()
  })

  it('refreshes once and replays the original request with the new token', async () => {
    const { session, authFetch } = await loadModules()
    session.setStoredSession({
      accessToken: 'old-token',
      refreshToken: 'refresh-1',
    })

    const fetchMock = vi.fn(
      async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = String(input)
        if (url.endsWith('/auth/refreshToken')) {
          return jsonResponse({ token: 'new-token', refreshToken: 'refresh-2' })
        }
        const authorization = new Headers(init?.headers).get('Authorization')
        if (authorization === 'Bearer old-token') {
          return new Response('expired', { status: 401 })
        }
        return jsonResponse([{ id: 'scan-1' }])
      }
    )
    vi.stubGlobal('fetch', fetchMock)

    const response = await authFetch('/api/v1/scans')

    expect(response.status).toBe(200)
    expect(await response.json()).toEqual([{ id: 'scan-1' }])
    expect(fetchMock).toHaveBeenCalledTimes(3)
    expect(session.getStoredSession()).toEqual({
      accessToken: 'new-token',
      refreshToken: 'refresh-2',
    })
  })

  it('clears the session when the refresh itself fails', async () => {
    const { session, authFetch } = await loadModules()
    session.setStoredSession({
      accessToken: 'old-token',
      refreshToken: 'refresh-1',
    })

    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      if (String(input).endsWith('/auth/refreshToken')) {
        return new Response('invalid refresh token', { status: 401 })
      }
      return new Response('expired', { status: 401 })
    })
    vi.stubGlobal('fetch', fetchMock)

    const response = await authFetch('/api/v1/scans')

    expect(response.status).toBe(401)
    expect(session.getStoredSession()).toEqual({
      accessToken: '',
      refreshToken: '',
    })
  })
})
