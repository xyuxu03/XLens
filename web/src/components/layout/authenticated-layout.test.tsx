import { useEffect, type ReactNode } from 'react'
import {
  RouterProvider,
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  useNavigate,
} from '@tanstack/react-router'
import '@/styles/index.css'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import { AuthenticatedLayout } from './authenticated-layout'

// Keep the test focused on the content shell: the surrounding chrome is
// irrelevant to navigation identity, animation and scroll behavior.
vi.mock('@/components/layout/app-sidebar', () => ({
  AppSidebar: () => null,
}))
vi.mock('@/components/layout/header', () => ({
  Header: ({ children }: { children?: ReactNode }) => (
    <header>{children}</header>
  ),
}))
vi.mock('@/components/layout/page-breadcrumb', () => ({
  PageBreadcrumb: () => null,
}))
vi.mock('@/components/profile-dropdown', () => ({
  ProfileDropdown: () => null,
}))
vi.mock('@/components/search', () => ({
  Search: () => null,
}))
vi.mock('@/components/skip-to-main', () => ({
  SkipToMain: () => null,
}))
vi.mock('@/components/theme-switch', () => ({
  ThemeSwitch: () => null,
}))
vi.mock('@/components/command-menu', () => ({
  CommandMenu: () => null,
}))
vi.mock('@/components/ui/sidebar', () => ({
  SidebarProvider: ({ children }: { children: ReactNode }) => <>{children}</>,
  SidebarInset: ({
    children,
    className,
  }: {
    children: ReactNode
    className?: string
  }) => (
    <div
      className={className}
      style={{ height: '100vh', display: 'flex', flexDirection: 'column' }}
    >
      {children}
    </div>
  ),
}))

let pageAMounts = 0
let pageBMounts = 0

function PageA() {
  const navigate = useNavigate()

  useEffect(() => {
    pageAMounts += 1
  }, [])

  return (
    <div style={{ minHeight: 2400 }}>
      <p>Page A</p>
      <button type='button' onClick={() => void navigate({ to: '/assets' })}>
        Page B
      </button>
    </div>
  )
}

function PageB() {
  const navigate = useNavigate()

  useEffect(() => {
    pageBMounts += 1
  }, [])

  return (
    <div style={{ minHeight: 2400 }}>
      <p>Page B</p>
      <button
        type='button'
        onClick={() => void navigate({ to: '/dashboard', search: { days: 7 } })}
      >
        Page A
      </button>
    </div>
  )
}

function PageSlow() {
  return (
    <div style={{ minHeight: 2400 }}>
      <p>Page Slow</p>
    </div>
  )
}

async function setupRouter(initialEntry = '/dashboard', slowDelayMs = 150) {
  const rootRoute = createRootRoute({ component: AuthenticatedLayout })
  const dashboardRoute = createRoute({
    getParentRoute: () => rootRoute,
    path: '/dashboard',
    validateSearch: (search: Record<string, unknown>) => ({
      days: typeof search.days === 'number' ? search.days : undefined,
    }),
    component: PageA,
  })
  const assetsRoute = createRoute({
    getParentRoute: () => rootRoute,
    path: '/assets',
    component: PageB,
  })
  const scansRoute = createRoute({
    getParentRoute: () => rootRoute,
    path: '/scans',
    beforeLoad: async () => {
      await new Promise((resolve) => setTimeout(resolve, slowDelayMs))
    },
    component: PageSlow,
  })
  const routeTree = rootRoute.addChildren([
    dashboardRoute,
    assetsRoute,
    scansRoute,
  ])
  const router = createRouter({
    routeTree,
    history: createMemoryHistory({ initialEntries: [initialEntry] }),
    defaultPreload: false,
    // Mirrors src/main.tsx: the layout owns scroll resets on committed matches.
    scrollRestoration: () => false,
  })

  const screen = await render(<RouterProvider router={router} />)
  await expect.element(screen.getByText(/^Page A/)).toBeInTheDocument()

  return { router, screen }
}

function contentNode() {
  const node = document.querySelector<HTMLElement>('#content')
  expect(node).not.toBeNull()
  return node!
}

function scrollNode() {
  const node = document.querySelector<HTMLElement>('[data-slot="app-scroll"]')
  expect(node).not.toBeNull()
  return node!
}

async function nextFrame() {
  await new Promise<void>((resolve) => requestAnimationFrame(() => resolve()))
}

describe('AuthenticatedLayout navigation stability', () => {
  beforeEach(() => {
    pageAMounts = 0
    pageBMounts = 0
  })

  afterEach(() => {
    const node = document.querySelector<HTMLElement>('[data-slot="app-scroll"]')
    if (node) node.scrollTop = 0
  })

  it('keeps the content node mounted, static, and scrolls to top on pathname navigation', async () => {
    const { screen } = await setupRouter()
    const main = contentNode()

    expect(main.getAnimations()).toHaveLength(0)
    expect(getComputedStyle(main).animationName).toBe('none')
    expect(getComputedStyle(main).opacity).toBe('1')

    const scroll = scrollNode()
    scroll.scrollTop = 600
    expect(scroll.scrollTop).toBe(600)

    await userEvent.click(screen.getByText('Page B'))
    await expect.element(screen.getByText('Page B')).toBeInTheDocument()

    expect(contentNode()).toBe(main)
    expect(main.getAnimations()).toHaveLength(0)
    expect(getComputedStyle(main).animationName).toBe('none')
    expect(getComputedStyle(main).opacity).toBe('1')
    expect(pageAMounts).toBe(1)
    expect(pageBMounts).toBe(1)

    await nextFrame()
    expect(scroll.scrollTop).toBe(0)
  })

  it('does not remount or scroll the outgoing page while the next route is pending', async () => {
    const { router } = await setupRouter()
    const main = contentNode()
    const scroll = scrollNode()

    scroll.scrollTop = 600
    expect(scroll.scrollTop).toBe(600)

    const navigation = router.navigate({ to: '/scans' })
    await new Promise((resolve) => setTimeout(resolve, 30))

    // The target URL has changed, but the new match is not committed yet.
    expect(router.state.status).toBe('pending')
    expect(router.state.location.pathname).toBe('/scans')
    expect(contentNode()).toBe(main)
    expect(scroll.scrollTop).toBe(600)
    expect(document.body.textContent).toContain('Page A')

    await navigation
    await nextFrame()

    expect(contentNode()).toBe(main)
    expect(scroll.scrollTop).toBe(0)
    expect(document.body.textContent).toContain('Page Slow')
  })

  it('keeps the node and scroll position for query-only updates', async () => {
    const { router } = await setupRouter('/dashboard?days=7')
    const main = contentNode()
    const scroll = scrollNode()

    scroll.scrollTop = 500
    expect(scroll.scrollTop).toBe(500)

    await router.navigate({ to: '/dashboard', search: { days: 30 } })

    expect(router.state.location.search).toEqual({ days: 30 })
    expect(contentNode()).toBe(main)
    expect(scroll.scrollTop).toBe(500)
    expect(pageAMounts).toBe(1)
  })
})
