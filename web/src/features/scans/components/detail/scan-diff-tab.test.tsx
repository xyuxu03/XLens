import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import { ScanDiffTab } from './scan-diff-tab'

const api = vi.hoisted(() => ({
  fetchScanDiffPaged: vi.fn(),
}))

vi.mock('@/api', async () => {
  const { queryKeys } = await import('@/api/query-keys')
  return {
    queryKeys,
    fetchScanDiffPaged: api.fetchScanDiffPaged,
  }
})

function makeAsset(
  id: string,
  type: Api.Asset.AssetType,
  value: string
): Api.Asset.Asset {
  return {
    id,
    project_id: 'project-1',
    type,
    value,
    source: 'scan',
    first_seen: '2026-01-01T00:00:00Z',
    last_seen: '2026-01-02T00:00:00Z',
    tags: [],
    attrs: {},
  } as Api.Asset.Asset
}

function renderTab(active = false, scanId = 'scan-1') {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={client}>
      <ScanDiffTab scanId={scanId} status='completed' active={active} />
    </QueryClientProvider>
  )
}

beforeEach(() => {
  vi.clearAllMocks()
  api.fetchScanDiffPaged.mockImplementation(
    async (
      scanId: string,
      opts: { limit: number; offset: number; type?: string }
    ) => {
      const isWebapp = opts.type === 'webapp'
      return {
        scan_id: scanId,
        since: '2026-01-01T00:00:00Z',
        asset_type: opts.type,
        total: isWebapp ? 45 : 50,
        scope_total: 50,
        by_type: { webapp: 45, subdomain: 5 },
        assets: [
          makeAsset(
            `${opts.type ?? 'all'}-${opts.offset}`,
            (opts.type ?? 'webapp') as Api.Asset.AssetType,
            `${opts.type ?? 'all'}.example.com`
          ),
        ],
        offset: opts.offset,
        limit: opts.limit,
        included: 1,
        has_more: true,
        truncated: true,
      }
    }
  )
})

afterEach(async () => {
  await cleanup()
})

describe('ScanDiffTab', () => {
  it('uses server paging with aggregate by_type counts and truncation note', async () => {
    const { getByText, getByRole } = await renderTab()

    await expect.element(getByText('all.example.com')).toBeInTheDocument()
    expect(api.fetchScanDiffPaged).toHaveBeenCalledWith(
      'scan-1',
      expect.objectContaining({ limit: 20, offset: 0, type: undefined }),
      expect.anything()
    )
    await expect
      .element(getByText(/共 50 条 · 始于 2026-01-01/))
      .toBeInTheDocument()

    const allButton = getByRole('button', { name: /全部/ })
    const webappButton = getByRole('button', { name: /webapp/ })
    expect(allButton.element().textContent).toContain('50')
    expect(webappButton.element().textContent).toContain('45')

    const note = getByText(/仅展示第 1–1 条 \/ 共 50 条/)
    await expect.element(note).toBeInTheDocument()

    await userEvent.click(webappButton)
    await vi.waitFor(() =>
      expect(api.fetchScanDiffPaged).toHaveBeenCalledWith(
        'scan-1',
        expect.objectContaining({ type: 'webapp', offset: 0, limit: 20 }),
        expect.anything()
      )
    )
    await expect.element(getByText('webapp.example.com')).toBeInTheDocument()
    await expect
      .element(getByText(/webapp 新增 45 条 · 始于 2026-01-01/))
      .toBeInTheDocument()
  })

  it('passes the next server offset when paging', async () => {
    const { getByRole, getByText } = await renderTab()
    await expect.element(getByText('all.example.com')).toBeInTheDocument()

    const nextButton = getByRole('button', { name: /下一页/ })
    await userEvent.click(nextButton)
    await vi.waitFor(() =>
      expect(api.fetchScanDiffPaged).toHaveBeenCalledWith(
        'scan-1',
        expect.objectContaining({ limit: 20, offset: 20 }),
        expect.anything()
      )
    )
  })
})
