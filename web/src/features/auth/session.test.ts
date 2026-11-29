import { beforeEach, describe, expect, it, vi } from 'vitest'
import { useAuthStore } from '@/stores/auth-store'
import { establishSession, safeInternalRedirect, toAuthUser } from './session'

const { getUserInfoMock } = vi.hoisted(() => ({
  getUserInfoMock: vi.fn(),
}))

vi.mock('@/api', () => ({
  fetchGetUserInfo: getUserInfoMock,
}))

const adminInfo: Api.Auth.UserInfo = {
  userId: 'usr_1',
  userName: 'alice',
  roles: ['admin'],
  buttons: [],
}

describe('toAuthUser', () => {
  it('maps backend user info to the XLens console user', () => {
    expect(toAuthUser(adminInfo)).toEqual({
      id: 'usr_1',
      username: 'alice',
      role: 'admin',
    })
  })

  it('uses the strongest role when several roles are returned', () => {
    expect(
      toAuthUser({
        ...adminInfo,
        roles: ['viewer', 'system_admin', 'admin'],
      })
    ).toMatchObject({ role: 'system_admin' })
  })

  it('rejects accounts without a known console role', () => {
    expect(() =>
      toAuthUser({
        ...adminInfo,
        roles: ['superuser'],
      })
    ).toThrow('当前账号没有有效的控制台角色')
  })
})

describe('safeInternalRedirect', () => {
  it('defaults to the dashboard when no redirect is supplied', () => {
    expect(safeInternalRedirect()).toBe('/dashboard')
  })

  it('allows internal paths', () => {
    expect(safeInternalRedirect('/assets?type=webapp')).toBe(
      '/assets?type=webapp'
    )
  })

  it.each([
    '//evil.example',
    'https://evil.example',
    'javascript:alert(1)',
    '\\\\evil.example',
  ])('rejects open-redirect target %s', (target) => {
    expect(safeInternalRedirect(target)).toBe('/dashboard')
  })
})

describe('establishSession', () => {
  beforeEach(() => {
    getUserInfoMock.mockReset()
    useAuthStore.getState().auth.reset()
  })

  it('stores the token pair and profile before returning the user', async () => {
    getUserInfoMock.mockResolvedValue(adminInfo)

    const user = await establishSession({
      accessToken: 'access-token',
      refreshToken: 'refresh-token',
    })

    expect(getUserInfoMock).toHaveBeenCalledOnce()
    expect(user).toEqual({
      id: 'usr_1',
      username: 'alice',
      role: 'admin',
    })

    const { auth } = useAuthStore.getState()
    expect(auth.accessToken).toBe('access-token')
    expect(auth.refreshToken).toBe('refresh-token')
    expect(auth.user).toEqual(user)
    expect(localStorage.getItem('token')).toBe('access-token')
    expect(localStorage.getItem('refreshToken')).toBe('refresh-token')
  })

  it('clears a half-established session when the profile call fails', async () => {
    getUserInfoMock.mockRejectedValue(new Error('session invalid'))

    await expect(
      establishSession({
        accessToken: 'access-token',
        refreshToken: 'refresh-token',
      })
    ).rejects.toThrow('session invalid')

    const { auth } = useAuthStore.getState()
    expect(auth.user).toBeNull()
    expect(auth.accessToken).toBe('')
    expect(auth.refreshToken).toBe('')
    expect(localStorage.getItem('token')).toBeNull()
    expect(localStorage.getItem('refreshToken')).toBeNull()
  })
})
