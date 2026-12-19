import { type ReactNode } from 'react'
import {
  Outlet,
  RouterProvider,
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  useNavigate,
} from '@tanstack/react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import { NavGroup } from './nav-group'
import { type NavItem } from './types'

// The shell chrome around the nav group is irrelevant here; only the link
// renderers and their viewTransition wiring are under test.
vi.mock('@/components/ui/sidebar', () => ({
  SidebarGroup: ({ children }: { children?: ReactNode }) => (
    <div>{children}</div>
  ),
  SidebarGroupLabel: ({ children }: { children?: ReactNode }) => (
    <div>{children}</div>
  ),
  SidebarMenu: ({ children }: { children?: ReactNode }) => <ul>{children}</ul>,
  SidebarMenuItem: ({ children }: { children?: ReactNode }) => (
    <li>{children}</li>
  ),
  SidebarMenuButton: ({ children }: { children?: ReactNode }) => (
    <div>{children}</div>
  ),
  SidebarMenuSub: ({ children }: { children?: ReactNode }) => (
    <ul>{children}</ul>
  ),
  SidebarMenuSubItem: ({ children }: { children?: ReactNode }) => (
    <li>{children}</li>
  ),
  SidebarMenuSubButton: ({ children }: { children?: ReactNode }) => (
    <div>{children}</div>
  ),
  useSidebar: () => ({
    state: 'expanded',
    isMobile: false,
    setOpenMobile: vi.fn(),
  }),
}))

vi.mock('@/hooks/use-capabilities', () => ({
  useAuthUserView: () => null,
}))

vi.mock('@/hooks/use-prefetch-on-hover', () => ({
  usePrefetchOnHover: () => ({}),
}))

// Render the collapsible group permanently open so the sub-link renderer is
// exercised without depending on Radix open/close state.
vi.mock('@/components/ui/collapsible', () => ({
  Collapsible: ({ children }: { children?: ReactNode }) => (
    <div>{children}</div>
  ),
  CollapsibleTrigger: ({ children }: { children?: ReactNode }) => (
    <div>{children}</div>
  ),
  CollapsibleContent: ({ children }: { children?: ReactNode }) => (
    <div>{children}</div>
  ),
}))

// Capture view transitions instead of running the real 200ms crossfade: the
// stub records the update callback and runs it synchronously, so navigation
// still commits and assertions stay deterministic.
let viewTransitionUpdates: Array<() => void> = []

beforeEach(() => {
  viewTransitionUpdates = []
  ;(document as { startViewTransition?: unknown }).startViewTransition = (
    update: () => void
  ) => {
    viewTransitionUpdates.push(update)
    update()
  }
})

afterEach(() => {
  delete (document as { startViewTransition?: unknown }).startViewTransition
})

function PageDashboard() {
  const navigate = useNavigate()

  return (
    <div>
      <p>Page Dashboard</p>
      {/* Deliberately outside the view transition: search/pagination updates
          navigate programmatically without `viewTransition`. */}
      <button type='button' onClick={() => void navigate({ to: '/assets' })}>
        Go to assets
      </button>
    </div>
  )
}

function PageScans() {
  return <p>Page Scans</p>
}

function PageAssets() {
  return <p>Page Assets</p>
}

const navItems: NavItem[] = [
  { title: '扫描任务', url: '/scans' },
  { title: '监控组', items: [{ title: '监控详情', url: '/assets' }] },
]

async function setupRouter(initialEntry = '/dashboard') {
  const rootRoute = createRootRoute({
    component: () => (
      <>
        <NavGroup title='平台' items={navItems} />
        <Outlet />
      </>
    ),
  })
  const dashboardRoute = createRoute({
    getParentRoute: () => rootRoute,
    path: '/dashboard',
    component: PageDashboard,
  })
  const scansRoute = createRoute({
    getParentRoute: () => rootRoute,
    path: '/scans',
    component: PageScans,
  })
  const assetsRoute = createRoute({
    getParentRoute: () => rootRoute,
    path: '/assets',
    component: PageAssets,
  })
  const routeTree = rootRoute.addChildren([
    dashboardRoute,
    scansRoute,
    assetsRoute,
  ])
  const router = createRouter({
    routeTree,
    history: createMemoryHistory({ initialEntries: [initialEntry] }),
    defaultPreload: false,
  })

  const screen = await render(<RouterProvider router={router} />)
  await expect.element(screen.getByText('Page Dashboard')).toBeInTheDocument()

  return { router, screen }
}

describe('NavGroup view transitions', () => {
  it('wraps sidebar link navigation commit in a view transition', async () => {
    const { screen } = await setupRouter()

    await userEvent.click(screen.getByRole('link', { name: '扫描任务' }))
    await expect.element(screen.getByText('Page Scans')).toBeInTheDocument()

    expect(viewTransitionUpdates).toHaveLength(1)
  })

  it('wraps collapsible sub-link navigation commit in a view transition', async () => {
    const { screen } = await setupRouter()

    await userEvent.click(screen.getByRole('link', { name: '监控详情' }))
    await expect.element(screen.getByText('Page Assets')).toBeInTheDocument()

    expect(viewTransitionUpdates).toHaveLength(1)
  })

  it('keeps plain programmatic navigation outside the view transition', async () => {
    const { screen } = await setupRouter()

    await userEvent.click(screen.getByText('Go to assets'))
    await expect.element(screen.getByText('Page Assets')).toBeInTheDocument()

    expect(viewTransitionUpdates).toHaveLength(0)
  })
})
