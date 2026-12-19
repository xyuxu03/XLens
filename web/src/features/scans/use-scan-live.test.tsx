import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { queryKeys } from '@/api'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { renderHook } from 'vitest-browser-react'
import { useScanLive } from './use-scan-live'

const realtime = vi.hoisted(() => ({
  options: null as null | {
    onEvent: (event: { event: string; id?: string; data: unknown }) => void
    onReset?: (reason?: string) => void
  },
  state: {
    state: 'live',
    lastSyncedAt: null as number | null,
    lastEventId: null as string | null,
    attempts: 0,
    error: undefined as string | undefined,
    isLive: true,
    retry: vi.fn(),
    restart: vi.fn(),
    markSynced: vi.fn(),
    settle: vi.fn(),
  },
}))

vi.mock('@/hooks/use-realtime-stream', () => ({
  useRealtimeStream: (options: typeof realtime.options) => {
    realtime.options = options
    return realtime.state
  },
}))

vi.mock('@/hooks/use-console-capabilities', () => ({
  useConsoleCapabilities: () => ({
    ready: true,
    resolved: true,
    streamVersion: 1,
    scanStream: true,
    scopeStream: true,
    eventWindow: true,
    compactScans: true,
    aggregateCounts: true,
  }),
}))

function makeClient() {
  return new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
}

function renderLive(client: QueryClient, scanRef = '7') {
  return renderHook(() => useScanLive(scanRef, {}), {
    wrapper: ({ children }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    ),
  })
}

async function waitFor(predicate: () => boolean, timeout = 1000) {
  const deadline = Date.now() + timeout
  while (Date.now() < deadline) {
    if (predicate()) return
    await new Promise((resolve) => setTimeout(resolve, 10))
  }
  expect(predicate()).toBe(true)
}

beforeEach(() => {
  vi.clearAllMocks()
  realtime.options = null
  realtime.state.state = 'live'
  realtime.state.isLive = true
})

afterEach(() => {
  vi.clearAllMocks()
})

describe('useScanLive', () => {
  it('invalidates seq-addressed asset/diff/observation caches by canonical id', async () => {
    const client = makeClient()
    client.setQueryData(queryKeys.scans.detail('7'), {
      id: 'scan_demo',
      seq: 7,
      status: 'running',
      progress: {},
      allowed_actions: ['view', 'pause', 'cancel'],
    })
    const params = { limit: 20, offset: 0, withTotal: true }
    client.setQueryData(queryKeys.scans.results('scan_demo', params), {
      scan_id: 'scan_demo',
      assets: [],
    })
    client.setQueryData(queryKeys.scans.diff('scan_demo'), {
      scan_id: 'scan_demo',
      assets: [],
    })
    client.setQueryData(queryKeys.scans.observations('scan_demo', params), {
      scan_id: 'scan_demo',
      items: [],
    })
    client.setQueryData(
      queryKeys.scans.eventsWindow('scan_demo', { limit: 300 }),
      { items: [] }
    )

    await renderLive(client, '7')
    expect(realtime.options).not.toBeNull()
    realtime.options!.onEvent({
      event: 'changed',
      id: '1',
      data: { scan_id: 'scan_demo', resources: ['results', 'diff', 'events'] },
    })

    await waitFor(
      () =>
        Boolean(
          client.getQueryState(queryKeys.scans.results('scan_demo', params))
            ?.isInvalidated
        ) &&
        Boolean(
          client.getQueryState(queryKeys.scans.diff('scan_demo'))?.isInvalidated
        ) &&
        Boolean(
          client.getQueryState(
            queryKeys.scans.observations('scan_demo', params)
          )?.isInvalidated
        )
    )
  })

  it('restarts a settled stream when a terminal task becomes active again', async () => {
    const client = makeClient()
    realtime.state.state = 'settled'
    realtime.state.isLive = false
    const { result } = await renderLive(client)

    result.current.syncStatus('failed')
    result.current.syncStatus('running')

    await waitFor(() => realtime.state.restart.mock.calls.length === 1)
    expect(realtime.state.restart).toHaveBeenCalledTimes(1)
  })

  it('updates stale allowed_actions when a snapshot changes status', async () => {
    const client = makeClient()
    client.setQueryData(queryKeys.scans.detail('7'), {
      id: 'scan_demo',
      seq: 7,
      status: 'running',
      progress: {},
      allowed_actions: ['view', 'pause', 'cancel'],
    })
    const { result } = await renderLive(client)
    realtime.options!.onEvent({
      event: 'snapshot',
      id: '2',
      data: { scan_id: 'scan_demo', status: 'paused' },
    })

    await waitFor(() => {
      const detail = client.getQueryData<Api.Scan.ScanDetail>(
        queryKeys.scans.detail('7')
      )
      return Boolean(
        detail?.status === 'paused' &&
        detail?.allowed_actions?.includes('resume') &&
        detail?.allowed_actions?.includes('cancel')
      )
    })
    await waitFor(() => result.current.actionsUnconfirmed === false)
  })
})
