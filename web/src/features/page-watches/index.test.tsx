import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render } from 'vitest-browser-react'
import { PageWatchesPage } from './index'

// ---------------------------------------------------------------------------
// Transport stubs: the page is exercised with the real react-query hooks so
// the enabled guards (not just the rendered copy) are covered.
// ---------------------------------------------------------------------------
const api = vi.hoisted(() => ({
  listProjects: vi.fn(),
  listWatches: vi.fn(),
  listObservations: vi.fn(),
  latestContent: vi.fn(),
  observationContent: vi.fn(),
  diff: vi.fn(),
  createWatch: vi.fn(),
  updateWatch: vi.fn(),
  deleteWatch: vi.fn(),
  setEnabled: vi.fn(),
}))

vi.mock('@/api', async () => {
  const { queryKeys } = await import('@/api/query-keys')
  return {
    queryKeys,
    fetchListProjects: api.listProjects,
    fetchListPageWatches: api.listWatches,
    fetchListWatchObservations: api.listObservations,
    fetchWatchLatestContent: api.latestContent,
    fetchWatchObservationContent: api.observationContent,
    fetchWatchDiff: api.diff,
    fetchCreatePageWatch: api.createWatch,
    fetchUpdatePageWatch: api.updateWatch,
    fetchDeletePageWatch: api.deleteWatch,
    fetchSetPageWatchEnabled: api.setEnabled,
  }
})

function makeProject(id: string, name = id): Api.Project.Project {
  return {
    id,
    seq: 1,
    name,
    scope_domains: [],
    scope_cidrs: [],
    created_at: '2026-01-01T00:00:00Z',
  }
}

function makeWatch(overrides: Partial<Api.PageWatch.Watch> = {}) {
  return {
    id: 'pw_1',
    project_id: 'proj_1',
    url: 'https://example.com/login',
    kind: 'page' as const,
    enabled: true,
    interval_seconds: 3_600,
    created_at: '2026-01-01T00:00:00Z',
    updated_at: '2026-01-01T00:00:00Z',
    ...overrides,
  }
}

function renderPage(projectId?: string) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return render(<PageWatchesPage projectId={projectId} />, {
    wrapper: ({ children }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    ),
  })
}

beforeEach(() => {
  vi.clearAllMocks()
  api.listProjects.mockResolvedValue([])
  api.listWatches.mockResolvedValue({
    items: [],
    total: 0,
    offset: 0,
    limit: 20,
  })
  api.listObservations.mockResolvedValue({
    items: [],
    total: 0,
    offset: 0,
    limit: 50,
  })
})

afterEach(async () => {
  await cleanup()
})

describe('页面监控项目选择', () => {
  it('没有项目时不发请求，也不展示加载失败', async () => {
    const screen = await renderPage()

    await expect
      .element(screen.getByText('暂无项目：请先创建项目后查看页面监控'))
      .toBeInTheDocument()
    expect(api.listWatches).not.toHaveBeenCalled()
    expect(document.body.textContent).not.toContain('数据加载失败')
    expect(document.body.textContent).not.toContain('project_id is required')
  })

  it('项目列表到达后自动选择首个项目并查询', async () => {
    api.listProjects.mockResolvedValue([makeProject('proj_1', '项目一')])
    api.listWatches.mockResolvedValue({
      items: [makeWatch()],
      total: 1,
      offset: 0,
      limit: 20,
    })

    const screen = await renderPage()

    await expect
      .element(screen.getByText('https://example.com/login'))
      .toBeInTheDocument()
    expect(api.listWatches).toHaveBeenCalledTimes(1)
    expect(api.listWatches).toHaveBeenCalledWith(
      expect.objectContaining({
        project_id: 'proj_1',
        limit: 20,
        offset: 0,
        with_total: true,
      })
    )
  })

  it('URL 中的 project_id 优先于项目列表首项', async () => {
    api.listProjects.mockResolvedValue([
      makeProject('proj_1', '项目一'),
      makeProject('proj_2', '项目二'),
    ])

    await renderPage('proj_2')

    await expect
      .poll(() => api.listWatches.mock.calls.length)
      .toBeGreaterThan(0)
    expect(api.listWatches).toHaveBeenCalledWith(
      expect.objectContaining({ project_id: 'proj_2' })
    )
  })

  it('已选项目请求失败时展示可重试的错误状态', async () => {
    api.listProjects.mockResolvedValue([makeProject('proj_1', '项目一')])
    api.listWatches.mockRejectedValue(new Error('后端暂时不可用'))

    const screen = await renderPage()

    await expect.element(screen.getByText('数据加载失败')).toBeInTheDocument()
    await expect.element(screen.getByText('后端暂时不可用')).toBeInTheDocument()
    await expect
      .element(screen.getByRole('button', { name: '重试' }))
      .toBeInTheDocument()
  })
})
