import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import { useAuthStore } from '@/stores/auth-store'
import { UserAuthForm } from './user-auth-form'

const { fetchLoginMock, getUserInfoMock, navigateMock } = vi.hoisted(() => ({
  fetchLoginMock: vi.fn(),
  getUserInfoMock: vi.fn(),
  navigateMock: vi.fn(),
}))

vi.mock('@/api', () => ({
  fetchLogin: fetchLoginMock,
  fetchGetUserInfo: getUserInfoMock,
}))

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    useNavigate: () => navigateMock,
  }
})

const adminInfo: Api.Auth.UserInfo = {
  userId: 'usr_1',
  userName: 'alice',
  roles: ['admin'],
  buttons: [],
}

const tokens = {
  token: 'access-token',
  refreshToken: 'refresh-token',
}

describe('UserAuthForm', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    getUserInfoMock.mockResolvedValue(adminInfo)
    useAuthStore.getState().auth.reset()
  })

  it('renders username and password fields', async () => {
    const screen = await render(<UserAuthForm />)

    await expect
      .element(screen.getByRole('textbox', { name: /^用户名$/ }))
      .toBeInTheDocument()
    await expect.element(screen.getByLabelText(/^密码$/)).toBeInTheDocument()
    await expect
      .element(screen.getByRole('button', { name: /^登录$/ }))
      .toBeInTheDocument()
  })

  it('validates that username and password are present', async () => {
    const screen = await render(<UserAuthForm />)

    await userEvent.click(screen.getByRole('button', { name: /^登录$/ }))

    await expect.element(screen.getByText('请输入用户名')).toBeInTheDocument()
    await expect.element(screen.getByText('请输入密码')).toBeInTheDocument()
    expect(fetchLoginMock).not.toHaveBeenCalled()
  })

  it('logs in, establishes the real session, and navigates to the dashboard', async () => {
    fetchLoginMock.mockResolvedValue(tokens)
    const screen = await render(<UserAuthForm />)

    await userEvent.fill(
      screen.getByRole('textbox', { name: /^用户名$/ }),
      'alice'
    )
    await userEvent.fill(screen.getByLabelText(/^密码$/), 'secret123')
    await userEvent.click(screen.getByRole('button', { name: /^登录$/ }))

    await vi.waitFor(() =>
      expect(fetchLoginMock).toHaveBeenCalledWith('alice', 'secret123')
    )
    await vi.waitFor(() =>
      expect(useAuthStore.getState().auth.user).toEqual({
        id: 'usr_1',
        username: 'alice',
        role: 'admin',
      })
    )

    const { auth } = useAuthStore.getState()
    expect(auth.accessToken).toBe('access-token')
    expect(auth.refreshToken).toBe('refresh-token')
    expect(localStorage.getItem('token')).toBe('access-token')
    expect(localStorage.getItem('refreshToken')).toBe('refresh-token')
    expect(getUserInfoMock).toHaveBeenCalledOnce()

    await vi.waitFor(() =>
      expect(navigateMock).toHaveBeenCalledWith({
        to: '/dashboard',
        replace: true,
        viewTransition: true,
      })
    )
  })

  it('honours an internal redirect target', async () => {
    fetchLoginMock.mockResolvedValue(tokens)
    const screen = await render(<UserAuthForm redirectTo='/settings' />)

    await userEvent.fill(
      screen.getByRole('textbox', { name: /^用户名$/ }),
      'alice'
    )
    await userEvent.fill(screen.getByLabelText(/^密码$/), 'secret123')
    await userEvent.click(screen.getByRole('button', { name: /^登录$/ }))

    await vi.waitFor(() =>
      expect(navigateMock).toHaveBeenCalledWith({
        to: '/settings',
        replace: true,
        viewTransition: true,
      })
    )
  })

  it('shows the backend login error inline and keeps the session empty', async () => {
    fetchLoginMock.mockRejectedValue(new Error('invalid username or password'))
    const screen = await render(<UserAuthForm />)

    await userEvent.fill(
      screen.getByRole('textbox', { name: /^用户名$/ }),
      'alice'
    )
    await userEvent.fill(screen.getByLabelText(/^密码$/), 'wrong-password')
    await userEvent.click(screen.getByRole('button', { name: /^登录$/ }))

    await expect
      .element(screen.getByText('invalid username or password'))
      .toBeInTheDocument()
    await expect.element(screen.getByRole('alert')).toBeInTheDocument()
    expect(navigateMock).not.toHaveBeenCalled()
    expect(getUserInfoMock).not.toHaveBeenCalled()

    const { auth } = useAuthStore.getState()
    expect(auth.user).toBeNull()
    expect(auth.accessToken).toBe('')
    expect(auth.refreshToken).toBe('')
  })
})
