import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import { useAuthStore } from '@/stores/auth-store'
import { SignUpForm } from './sign-up-form'

const { fetchRegisterMock, getUserInfoMock, navigateMock } = vi.hoisted(() => ({
  fetchRegisterMock: vi.fn(),
  getUserInfoMock: vi.fn(),
  navigateMock: vi.fn(),
}))

vi.mock('@/api', () => ({
  fetchRegister: fetchRegisterMock,
  fetchGetUserInfo: getUserInfoMock,
}))

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    useNavigate: () => navigateMock,
  }
})

const systemAdminInfo: Api.Auth.UserInfo = {
  userId: 'usr_admin',
  userName: 'root',
  roles: ['system_admin'],
  buttons: [],
}

const tokens = {
  token: 'access-token',
  refreshToken: 'refresh-token',
}

describe('SignUpForm', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    getUserInfoMock.mockResolvedValue(systemAdminInfo)
    useAuthStore.getState().auth.reset()
  })

  it('renders username, password, confirmation, and submit controls', async () => {
    const screen = await render(<SignUpForm />)

    await expect
      .element(screen.getByRole('textbox', { name: /^管理员用户名$/ }))
      .toBeInTheDocument()
    await expect.element(screen.getByLabelText(/^密码$/)).toBeInTheDocument()
    await expect
      .element(screen.getByLabelText(/^确认密码$/))
      .toBeInTheDocument()
    await expect
      .element(screen.getByRole('button', { name: /^创建管理员并进入控制台$/ }))
      .toBeInTheDocument()
  })

  it('validates all required fields', async () => {
    const screen = await render(<SignUpForm />)

    await userEvent.click(
      screen.getByRole('button', { name: /^创建管理员并进入控制台$/ })
    )

    await expect.element(screen.getByText('请输入用户名')).toBeInTheDocument()
    await expect
      .element(screen.getByText('密码至少需要 8 个字符'))
      .toBeInTheDocument()
    await expect.element(screen.getByText('请再次输入密码')).toBeInTheDocument()
    expect(fetchRegisterMock).not.toHaveBeenCalled()
  })

  it('shows a mismatch error when passwords differ', async () => {
    const screen = await render(<SignUpForm />)

    await userEvent.fill(
      screen.getByRole('textbox', { name: /^管理员用户名$/ }),
      'root'
    )
    await userEvent.fill(screen.getByLabelText(/^密码$/), 'secret123')
    await userEvent.fill(screen.getByLabelText(/^确认密码$/), 'secret124')
    await userEvent.click(
      screen.getByRole('button', { name: /^创建管理员并进入控制台$/ })
    )

    await expect
      .element(screen.getByText('两次输入的密码不一致'))
      .toBeInTheDocument()
    expect(fetchRegisterMock).not.toHaveBeenCalled()
  })

  it('registers the first system admin and enters the console', async () => {
    fetchRegisterMock.mockResolvedValue(tokens)
    const screen = await render(<SignUpForm />)

    await userEvent.fill(
      screen.getByRole('textbox', { name: /^管理员用户名$/ }),
      'root'
    )
    await userEvent.fill(screen.getByLabelText(/^密码$/), 'secret123')
    await userEvent.fill(screen.getByLabelText(/^确认密码$/), 'secret123')
    await userEvent.click(
      screen.getByRole('button', { name: /^创建管理员并进入控制台$/ })
    )

    await vi.waitFor(() =>
      expect(fetchRegisterMock).toHaveBeenCalledWith('root', 'secret123')
    )
    await vi.waitFor(() =>
      expect(useAuthStore.getState().auth.user).toEqual({
        id: 'usr_admin',
        username: 'root',
        role: 'system_admin',
      })
    )

    const { auth } = useAuthStore.getState()
    expect(auth.accessToken).toBe('access-token')
    expect(auth.refreshToken).toBe('refresh-token')
    expect(getUserInfoMock).toHaveBeenCalledOnce()

    await vi.waitFor(() =>
      expect(navigateMock).toHaveBeenCalledWith({
        to: '/dashboard',
        replace: true,
      })
    )
  })

  it('shows a backend registration error inline', async () => {
    fetchRegisterMock.mockRejectedValue(
      new Error(
        'registration is closed: accounts are created by the system_admin'
      )
    )
    const screen = await render(<SignUpForm />)

    await userEvent.fill(
      screen.getByRole('textbox', { name: /^管理员用户名$/ }),
      'root'
    )
    await userEvent.fill(screen.getByLabelText(/^密码$/), 'secret123')
    await userEvent.fill(screen.getByLabelText(/^确认密码$/), 'secret123')
    await userEvent.click(
      screen.getByRole('button', { name: /^创建管理员并进入控制台$/ })
    )

    await expect
      .element(
        screen.getByText(
          'registration is closed: accounts are created by the system_admin'
        )
      )
      .toBeInTheDocument()
    await expect.element(screen.getByRole('alert')).toBeInTheDocument()
    expect(navigateMock).not.toHaveBeenCalled()
    expect(useAuthStore.getState().auth.user).toBeNull()
  })
})
