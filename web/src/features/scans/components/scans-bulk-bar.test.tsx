import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import { clearStoredSession } from '@/api/auth-session'
import { restoreNetworkMock, useNetworkMock } from '@/api/tests/network'
import { ScansBulkBar } from './scans-bulk-bar'

function makeScan(id: string, seq: number): Api.Scan.Scan {
  return {
    id,
    seq,
    project_id: 'project-1',
    target_set_id: 'target-1',
    name: `任务 ${seq}`,
    pipeline: 'web',
    status: 'running',
    progress: {
      total_jobs: 1,
      queued: 0,
      leased: 0,
      running: 0,
      done: 0,
      failed: 0,
      cancelled: 0,
      findings: 0,
    },
    created_at: '2026-01-01T00:00:00Z',
  }
}

beforeEach(() => {
  clearStoredSession()
})

afterEach(() => {
  restoreNetworkMock()
  clearStoredSession()
  vi.unstubAllGlobals()
})

describe('ScansBulkBar', () => {
  it('dedupes the same task, retains failed items, and shows current status', async () => {
    const calls = useNetworkMock(() => ({
      data: {
        succeeded: 1,
        failed: 1,
        items: [
          { id: 'scan_1', ok: false, error: '状态冲突', status: 'cancelled' },
          { id: 'scan_2', ok: true },
        ],
      },
    }))
    const onRetainSelection = vi.fn()
    const onClearSelection = vi.fn()
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })

    const selected = [
      makeScan('scan_1', 1),
      // Same seq/identity in another projection must not be submitted twice.
      makeScan('1', 1),
      makeScan('scan_2', 2),
    ]
    const { getByRole, getByText } = await render(
      <QueryClientProvider client={client}>
        <ScansBulkBar
          selected={selected}
          filteredCount={10}
          onClearSelection={onClearSelection}
          onRetainSelection={onRetainSelection}
        />
      </QueryClientProvider>
    )

    await userEvent.click(getByRole('button', { name: '暂停' }))
    await vi.waitFor(() =>
      expect(onRetainSelection).toHaveBeenCalledWith(['scan_1'])
    )
    expect(calls[0]).toMatchObject({
      url: '/scans/batch',
      method: 'post',
      data: { action: 'pause', ids: ['scan_1', 'scan_2'], mode: 'drain' },
    })
    expect(onClearSelection).not.toHaveBeenCalled()
    await expect
      .element(getByText(/状态冲突（当前状态：已取消）/))
      .toBeInTheDocument()
    await cleanup()
  })
})
