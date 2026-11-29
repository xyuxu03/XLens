import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const sampleUser = {
  id: 'usr_1',
  username: 'operator',
  role: 'admin' as const,
}

async function importAuthStore(resetModules = true) {
  if (resetModules) vi.resetModules()
  const session = await import('@/api/auth-session')
  const { useAuthStore } = await import('./auth-store')
  return { useAuthStore, session }
}

describe('useAuthStore', () => {
  beforeEach(() => {
    vi.resetModules()
    localStorage.clear()
  })

  afterEach(() => {
    localStorage.clear()
  })

  it('starts with an empty session when nothing is persisted', async () => {
    const { useAuthStore } = await importAuthStore()

    expect(useAuthStore.getState().auth.accessToken).toBe('')
    expect(useAuthStore.getState().auth.refreshToken).toBe('')
    expect(useAuthStore.getState().auth.user).toBeNull()
  })

  it('hydrates tokens from the legacy localStorage keys', async () => {
    localStorage.setItem('token', 'persisted-access')
    localStorage.setItem('refreshToken', 'persisted-refresh')

    const { createAuthStore } = await import('./auth-store')
    const store = createAuthStore()

    expect(store.getState().auth.accessToken).toBe('persisted-access')
    expect(store.getState().auth.refreshToken).toBe('persisted-refresh')
  })

  it('persists a complete session and a reload reads it back', async () => {
    const { useAuthStore } = await importAuthStore()

    useAuthStore.getState().auth.setSession({
      accessToken: 'access-1',
      refreshToken: 'refresh-1',
      user: sampleUser,
    })

    expect(useAuthStore.getState().auth.user).toEqual(sampleUser)

    vi.resetModules()
    const { useAuthStore: reloaded } = await importAuthStore()

    expect(reloaded.getState().auth.accessToken).toBe('access-1')
    expect(reloaded.getState().auth.refreshToken).toBe('refresh-1')
  })

  it('updates the signed-in user via setUser', async () => {
    const { useAuthStore } = await importAuthStore()

    useAuthStore.getState().auth.setUser(sampleUser)

    expect(useAuthStore.getState().auth.user).toEqual(sampleUser)
  })

  it('keeps the legacy setAccessToken helper working', async () => {
    const { useAuthStore } = await importAuthStore()
    useAuthStore.getState().auth.setSession({
      accessToken: 'access-1',
      refreshToken: 'refresh-1',
    })

    useAuthStore.getState().auth.setAccessToken('access-2')

    expect(useAuthStore.getState().auth.accessToken).toBe('access-2')
    expect(localStorage.getItem('token')).toBe('access-2')
    expect(localStorage.getItem('refreshToken')).toBe('refresh-1')
  })

  it('reset clears user and both tokens and drops persistence', async () => {
    const { useAuthStore } = await importAuthStore()
    useAuthStore.getState().auth.setSession({
      accessToken: 'will-be-cleared',
      refreshToken: 'refresh-will-be-cleared',
      user: sampleUser,
    })

    useAuthStore.getState().auth.reset()

    expect(useAuthStore.getState().auth.user).toBeNull()
    expect(useAuthStore.getState().auth.accessToken).toBe('')
    expect(useAuthStore.getState().auth.refreshToken).toBe('')
    expect(localStorage.getItem('token')).toBeNull()
    expect(localStorage.getItem('refreshToken')).toBeNull()

    vi.resetModules()
    const { useAuthStore: reloaded } = await importAuthStore()

    expect(reloaded.getState().auth.user).toBeNull()
    expect(reloaded.getState().auth.accessToken).toBe('')
    expect(reloaded.getState().auth.refreshToken).toBe('')
  })

  it('mirrors session refresh and logout performed by the API layer', async () => {
    const { useAuthStore, session } = await importAuthStore()
    useAuthStore.getState().auth.setUser(sampleUser)

    session.setStoredSession({
      accessToken: 'refreshed',
      refreshToken: 'refreshed-refresh',
    })

    expect(useAuthStore.getState().auth.accessToken).toBe('refreshed')
    expect(useAuthStore.getState().auth.refreshToken).toBe('refreshed-refresh')
    expect(useAuthStore.getState().auth.user).toEqual(sampleUser)

    session.clearStoredSession()

    expect(useAuthStore.getState().auth.user).toBeNull()
    expect(useAuthStore.getState().auth.accessToken).toBe('')
  })
})
