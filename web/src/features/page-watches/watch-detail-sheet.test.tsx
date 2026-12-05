import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import { buildWatchColumns, type WatchRowContext } from './watch-columns'
import { WatchDetailSheet } from './watch-detail-sheet'

// ---------------------------------------------------------------------------
// Hook stubs: the detail sheet reads everything through ./query — mocking
// that module keeps these tests focused on permission + text rendering
// (no react-query provider, no network).
// ---------------------------------------------------------------------------
const mockData = vi.hoisted(() => ({
  observations: [] as Api.PageWatch.Observation[],
  latest: null as Api.PageWatch.LatestContent | null,
  observation: null as Api.PageWatch.ObservationContent | null,
  diff: null as Api.PageWatch.DiffResult | null,
}))

vi.mock('./query', () => ({
  useWatchObservations: () => ({
    data: mockData.observations,
    isLoading: false,
    isFetching: false,
    error: null,
  }),
  useWatchLatestBody: () => ({
    data: mockData.latest,
    isLoading: false,
    isFetching: false,
    error: null,
  }),
  useObservationBody: () => ({
    data: mockData.observation,
    isLoading: false,
    isFetching: false,
    error: null,
  }),
  useWatchDiff: () => ({
    data: mockData.diff,
    isLoading: false,
    isFetching: false,
    error: null,
  }),
  usePageWatches: () => ({ data: { items: [], total: 0 } }),
  usePageWatchMutations: () => ({
    create: { isPending: false },
    update: { isPending: false },
    remove: { isPending: false },
    toggle: { isPending: false },
  }),
}))

const makeWatch = (
  overrides: Partial<Api.PageWatch.Watch> = {}
): Api.PageWatch.Watch => ({
  id: 'pw_1',
  project_id: 'proj_1',
  url: 'https://example.com/login',
  kind: 'page',
  enabled: true,
  interval_seconds: 3_600_000_000_000,
  last_status: 200,
  last_hash: 'hash-1',
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
  ...overrides,
})

const makeObservation = (
  id: number,
  overrides: Partial<Api.PageWatch.Observation> = {}
): Api.PageWatch.Observation => ({
  id,
  watch_id: 'pw_1',
  status_code: 200,
  body_hash: `hash-${id}`,
  length: 1024,
  similarity: 0.97,
  change_kind: 'body',
  fetched_at: '2026-01-01T00:00:00Z',
  ...overrides,
})

/** The sheet renders into a portal — page-level text all live in document.body. */
function pageText(): string {
  return document.body.textContent ?? ''
}

beforeEach(() => {
  mockData.observations = [makeObservation(2), makeObservation(1)]
  mockData.latest = null
  mockData.observation = null
  mockData.diff = null
})

describe('页面监控行权限', () => {
  async function renderCell(column: unknown, watch: Api.PageWatch.Watch) {
    const cell = (column as { cell?: (ctx: unknown) => React.ReactNode }).cell
    return render(
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
      <>{cell?.({ row: { original: watch } } as any)}</>
    )
  }

  it('viewer rows render a badge instead of the switch', async () => {
    const context: WatchRowContext = {
      canWrite: false,
      onToggle: vi.fn(),
      onEdit: vi.fn(),
      onDelete: vi.fn(),
    }
    const columns = buildWatchColumns(context)
    const { container } = await renderCell(
      columns.find((column) => column.id === 'enabled'),
      makeWatch()
    )
    expect(container.querySelectorAll('[role="switch"]').length).toBe(0)
  })

  it('admin rows expose the switch', async () => {
    const context: WatchRowContext = {
      canWrite: true,
      onToggle: vi.fn(),
      onEdit: vi.fn(),
      onDelete: vi.fn(),
    }
    const columns = buildWatchColumns(context)
    const { container } = await renderCell(
      columns.find((column) => column.id === 'enabled'),
      makeWatch()
    )
    expect(container.querySelectorAll('[role="switch"]').length).toBe(1)
  })
})

describe('页面监控详情面板', () => {
  it('viewer sees metadata but never body/diff entry points', async () => {
    await render(
      <WatchDetailSheet
        watches={makeWatch()}
        projectId='proj_1'
        canViewBody={false}
        onOpenChange={() => undefined}
      />
    )
    expect(pageText()).toContain('观测历史')
    expect(pageText()).toContain('正文与对比仅管理员可见')
    expect(pageText()).not.toContain('查看最新正文')
    expect(pageText()).not.toContain('对比最近两次')
  })

  it('admin opens the latest body; content renders as TEXT only', async () => {
    mockData.latest = {
      body_hash: 'hash-latest',
      body: '<script>steal("SESSION-SENTINEL")</script><img src=x onerror=alert(1)>',
      content_type: 'text/html',
    }
    const { getByRole } = await render(
      <WatchDetailSheet
        watches={makeWatch()}
        projectId='proj_1'
        canViewBody
        onOpenChange={() => undefined}
      />
    )
    await userEvent.click(getByRole('button', { name: '查看最新正文' }))
    const pre = document.querySelector('pre')
    expect(pre).not.toBeNull()
    // escape-only rendering inside the pane: no script/img/inline handlers
    // ever come to life (the harness's own page scripts stay untouched).
    expect(pre?.querySelectorAll('script').length).toBe(0)
    expect(pre?.querySelectorAll('img').length).toBe(0)
    expect(pre?.querySelectorAll('[onerror]').length).toBe(0)
    // and the pane itself was never constexpr-HTML: text nodes only.
    expect(pre?.textContent).toContain('<script>')
  })

  it('renders the diff truncation notice as text, not markup', async () => {
    mockData.diff = {
      from_hash: 'h1',
      to_hash: 'h2',
      from_length: 1,
      to_length: 2,
      similarity: 0.5,
      changed: true,
      diff: '+ one line',
      truncated: true,
    }
    const { getByRole, getByText } = await render(
      <WatchDetailSheet
        watches={makeWatch()}
        projectId='proj_1'
        canViewBody
        onOpenChange={() => undefined}
      />
    )
    await userEvent.click(getByRole('button', { name: '对比最近两次' }))
    await expect.element(getByText(/对比内容过大，已截断/)).toBeInTheDocument()
    expect(pageText()).toContain('+ one line')
    const diffPre = Array.from(document.querySelectorAll('pre')).find((node) =>
      node.textContent?.includes('+ one line')
    )
    expect(diffPre).toBeDefined()
    expect(diffPre?.querySelectorAll('script').length).toBe(0)
  })
})

describe('页面监控创建对话框', () => {
  it('blocks save on invalid URL and accepts a valid target', async () => {
    const { WatchFormDialog } = await import('./watch-form-dialog')
    const onSubmit = vi.fn()
    const { getByRole, getByLabelText, getByText } = await render(
      <WatchFormDialog
        open
        onOpenChange={() => undefined}
        watch={null}
        projectId='proj_1'
        saving={false}
        onSubmit={onSubmit}
      />
    )
    await userEvent.fill(getByLabelText('监控 URL'), '')
    await userEvent.click(getByRole('button', { name: '创建监控' }))
    expect(onSubmit).not.toHaveBeenCalled()
    await expect
      .element(getByText('请填写要监控的 http(s) URL'))
      .toBeInTheDocument()

    await userEvent.fill(getByLabelText('监控 URL'), 'https://example.com/x')
    await userEvent.click(getByRole('button', { name: '创建监控' }))
    expect(onSubmit).toHaveBeenCalledWith({
      mode: 'create',
      data: expect.objectContaining({
        project_id: 'proj_1',
        url: 'https://example.com/x',
        interval_seconds: 3600,
      }),
    })
  })

  it('rejects credential-bearing URLs locally without posting', async () => {
    const { WatchFormDialog } = await import('./watch-form-dialog')
    const onSubmit = vi.fn()
    const { getByRole, getByLabelText, getByText } = await render(
      <WatchFormDialog
        open
        onOpenChange={() => undefined}
        watch={null}
        projectId='proj_1'
        saving={false}
        onSubmit={onSubmit}
      />
    )
    await userEvent.fill(
      getByLabelText('监控 URL'),
      'https://user:pass@example.com/'
    )
    await userEvent.click(getByRole('button', { name: '创建监控' }))
    expect(onSubmit).not.toHaveBeenCalled()
    await expect.element(getByText('URL 不能包含凭据')).toBeInTheDocument()
  })
})
