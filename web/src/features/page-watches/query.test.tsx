import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render } from 'vitest-browser-react'
import {
  useObservationBody,
  usePageWatches,
  useWatchDiff,
  useWatchLatestBody,
  useWatchObservations,
} from './query'

const api = vi.hoisted(() => ({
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

const observation: Api.PageWatch.Observation = {
  id: 1,
  watch_id: 'pw_1',
  status_code: 200,
  body_hash: 'hash',
  length: 10,
  similarity: 1,
  change_kind: 'unchanged',
  fetched_at: '2026-01-01T00:00:00Z',
}

function Probe({
  projectId,
  watchId,
}: {
  projectId: string
  watchId?: string
}) {
  usePageWatches({ project_id: projectId })
  useWatchObservations(watchId, projectId)
  useWatchLatestBody(watchId, projectId, true)
  useObservationBody(watchId, 1, projectId, true)
  useWatchDiff(watchId, projectId, 2, 1, true)
  return null
}

function renderProbe(props: { projectId: string; watchId?: string }) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return render(<Probe {...props} />, {
    wrapper: ({ children }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    ),
  })
}

beforeEach(() => {
  vi.clearAllMocks()
  api.listWatches.mockResolvedValue({
    items: [],
    total: 0,
    offset: 0,
    limit: 20,
  })
  api.listObservations.mockResolvedValue({
    items: [observation],
    total: 1,
    offset: 0,
    limit: 50,
  })
  api.latestContent.mockResolvedValue({
    body_hash: 'hash',
    body: 'latest',
    content_type: 'text/html',
  })
  api.observationContent.mockResolvedValue({
    observation,
    body: 'observed',
    content_type: 'text/html',
  })
  api.diff.mockResolvedValue({
    from_hash: 'a',
    to_hash: 'b',
    from_length: 10,
    to_length: 10,
    similarity: 1,
    changed: false,
    diff: '',
    truncated: false,
  })
})

afterEach(async () => {
  await cleanup()
})

describe('页面监控查询守卫', () => {
  it('空 project_id 时列表与观测/正文/diff 查询都不发请求', async () => {
    await renderProbe({ projectId: '', watchId: 'pw_1' })
    await new Promise((resolve) => setTimeout(resolve, 50))

    expect(api.listWatches).not.toHaveBeenCalled()
    expect(api.listObservations).not.toHaveBeenCalled()
    expect(api.latestContent).not.toHaveBeenCalled()
    expect(api.observationContent).not.toHaveBeenCalled()
    expect(api.diff).not.toHaveBeenCalled()
  })

  it('有 project_id 时按项目发起列表与观测请求', async () => {
    await renderProbe({ projectId: 'proj_1', watchId: 'pw_1' })

    await expect.poll(() => api.listWatches.mock.calls.length).toBe(1)
    await expect.poll(() => api.listObservations.mock.calls.length).toBe(1)
    expect(api.listWatches).toHaveBeenCalledWith(
      expect.objectContaining({ project_id: 'proj_1' })
    )
    expect(api.listObservations).toHaveBeenCalledWith(
      'pw_1',
      expect.objectContaining({ project_id: 'proj_1' })
    )
  })
})
