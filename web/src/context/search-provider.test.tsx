import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render, type RenderResult } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import { SearchProvider } from '@/context/search-provider'

const COMMAND_MENU_PLACEHOLDER = '输入命令或搜索…'

const mocks = vi.hoisted(() => ({
  navigate: vi.fn(),
  setTheme: vi.fn(),
  role: undefined as string | null | undefined,
}))

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    useNavigate: () => mocks.navigate,
  }
})

vi.mock('@/context/theme-provider', () => ({
  useTheme: () => ({ setTheme: mocks.setTheme }),
}))

vi.mock('@/hooks/use-capabilities', () => ({
  useAuthUserView: () =>
    mocks.role == null
      ? null
      : {
          name: 'tester',
          role: mocks.role,
          roleLabel: mocks.role,
        },
}))

type ShortcutModifier = 'Control' | 'Meta'

async function renderWithSearchProvider() {
  return await render(<SearchProvider>{null}</SearchProvider>)
}

/**
 * Open the palette by shortcut, retrying while the keydown listener may not be mounted yet.
 * Waits between attempts so a successful toggle is not immediately undone by a second chord.
 */
async function openCommandPalette(
  screen: RenderResult,
  modifier: ShortcutModifier = 'Control'
) {
  await vi.waitFor(
    async () => {
      const isCommandPaletteOpen =
        document.querySelector(
          `[placeholder="${COMMAND_MENU_PLACEHOLDER}"]`
        ) !== null

      if (!isCommandPaletteOpen) {
        await userEvent.keyboard(`{${modifier}>}k{/${modifier}}`)
      }

      await expect
        .element(screen.getByPlaceholder(COMMAND_MENU_PLACEHOLDER))
        .toBeInTheDocument()
    },
    { interval: 50, timeout: 5000 }
  )
}

describe('SearchProvider and CommandMenu', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    mocks.role = undefined
  })

  it('renders the command palette with Chinese navigation and theme commands', async () => {
    const screen = await renderWithSearchProvider()

    await openCommandPalette(screen)

    await expect
      .element(screen.getByPlaceholder(COMMAND_MENU_PLACEHOLDER))
      .toBeInTheDocument()
    await expect.element(screen.getByText('平台')).toBeInTheDocument()
    await expect.element(screen.getByText('扫描任务')).toBeInTheDocument()
    await expect.element(screen.getByText('资产中心')).toBeInTheDocument()
    await expect.element(screen.getByText('主题')).toBeInTheDocument()
    await expect.element(screen.getByText('浅色')).toBeInTheDocument()
    await expect.element(screen.getByText('深色')).toBeInTheDocument()
    await expect.element(screen.getByText('跟随系统')).toBeInTheDocument()
  })

  it('hides admin-only navigation for anonymous users', async () => {
    const screen = await renderWithSearchProvider()

    await openCommandPalette(screen)

    await expect
      .element(screen.getByText('系统', { exact: true }))
      .not.toBeInTheDocument()
  })

  it('does not show the dialog content when search is closed', async () => {
    const { getByPlaceholder } = await renderWithSearchProvider()

    await expect
      .element(getByPlaceholder(COMMAND_MENU_PLACEHOLDER))
      .not.toBeInTheDocument()
  })

  it.each([
    ['Ctrl', 'Control'],
    ['Cmd', 'Meta'],
  ] as const)(
    'opens the command menu when %s + K is pressed',
    async (_label, modifier) => {
      const screen = await renderWithSearchProvider()

      await expect
        .element(screen.getByPlaceholder(COMMAND_MENU_PLACEHOLDER))
        .not.toBeInTheDocument()

      await openCommandPalette(screen, modifier)

      await expect
        .element(screen.getByPlaceholder(COMMAND_MENU_PLACEHOLDER))
        .toBeInTheDocument()
    }
  )

  it('navigates to a top-level route and closes the palette when a nav item is selected', async () => {
    const screen = await renderWithSearchProvider()

    await openCommandPalette(screen)

    await userEvent.click(screen.getByText('扫描任务'))

    expect(mocks.navigate).toHaveBeenCalledWith({ to: '/scans' })
    await expect
      .element(screen.getByPlaceholder(COMMAND_MENU_PLACEHOLDER))
      .not.toBeInTheDocument()
  })

  it('navigates for nested sidebar items (group with sub-items)', async () => {
    mocks.role = 'admin'
    const screen = await renderWithSearchProvider()
    const { getByPlaceholder, getByRole } = screen

    await openCommandPalette(screen)

    await userEvent.click(getByRole('option', { name: '系统设置 通用设置' }))

    expect(mocks.navigate).toHaveBeenCalledWith({ to: '/settings' })
    await expect
      .element(getByPlaceholder(COMMAND_MENU_PLACEHOLDER))
      .not.toBeInTheDocument()
  })

  it('applies theme and closes the palette when a theme command is chosen', async () => {
    const screen = await renderWithSearchProvider()

    await openCommandPalette(screen)

    await userEvent.click(screen.getByText('深色'))

    expect(mocks.setTheme).toHaveBeenCalledWith('dark')
    await expect
      .element(screen.getByPlaceholder(COMMAND_MENU_PLACEHOLDER))
      .not.toBeInTheDocument()
  })

  it('shows empty state when the filter matches nothing', async () => {
    const screen = await renderWithSearchProvider()

    await openCommandPalette(screen)

    await userEvent.fill(
      screen.getByPlaceholder(COMMAND_MENU_PLACEHOLDER),
      'zzzz-no-match-xxxx'
    )

    await expect
      .element(screen.getByText('没有找到匹配的结果。'))
      .toBeInTheDocument()
  })

  it('filters system navigation by the admin role', async () => {
    mocks.role = 'admin'
    const screen = await renderWithSearchProvider()

    await openCommandPalette(screen)

    await expect
      .element(screen.getByText('系统', { exact: true }))
      .toBeInTheDocument()
    await expect
      .element(screen.getByRole('option', { name: '系统设置 通知设置' }))
      .toBeInTheDocument()
    await expect
      .element(screen.getByRole('option', { name: '系统设置 用户与角色' }))
      .not.toBeInTheDocument()
    await expect
      .element(screen.getByRole('option', { name: '系统设置 审计日志' }))
      .not.toBeInTheDocument()
  })

  it('shows audit log navigation for system admins', async () => {
    mocks.role = 'system_admin'
    const screen = await renderWithSearchProvider()

    await openCommandPalette(screen)

    await expect
      .element(screen.getByRole('option', { name: '系统设置 审计日志' }))
      .toBeInTheDocument()
  })

  it('hides system navigation for viewer accounts', async () => {
    mocks.role = 'viewer'
    const screen = await renderWithSearchProvider()

    await openCommandPalette(screen)

    await expect
      .element(screen.getByText('系统', { exact: true }))
      .not.toBeInTheDocument()
    await expect.element(screen.getByText('扫描任务')).toBeInTheDocument()
  })
})
