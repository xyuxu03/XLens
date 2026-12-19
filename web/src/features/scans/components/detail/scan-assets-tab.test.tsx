import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import { ScanAssetsTab } from './scan-assets-tab'

const api = vi.hoisted(() => ({
  fetchScanResults: vi.fn(),
  fetchScanObservations: vi.fn(),
}))

vi.mock('@/api', async () => {
  const { queryKeys } = await import('@/api/query-keys')
  return {
    queryKeys,
    fetchScanResults: api.fetchScanResults,
    fetchScanObservations: api.fetchScanObservations,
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

function renderTab(
  scanId = 'scan-1',
  assetCounts: Record<string, number> = { webapp: 30, subdomain: 20 }
) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={client}>
      <ScanAssetsTab scanId={scanId} assetCounts={assetCounts} active={false} />
    </QueryClientProvider>
  )
}

beforeEach(() => {
  vi.clearAllMocks()
  api.fetchScanResults.mockImplementation(
    async (
      scanId: string,
      opts: {
        type?: string
        limit: number
        offset: number
        withTotal: boolean
      }
    ) => ({
      scan_id: scanId,
      assets: [
        makeAsset(
          `${opts.type ?? 'all'}-${opts.offset}`,
          (opts.type ?? 'webapp') as Api.Asset.AssetType,
          `${opts.type ?? 'all'}.example.com`
        ),
      ],
      observations: [],
      asset_type: opts.type,
      total: opts.type === 'webapp' ? 30 : 50,
      offset: opts.offset,
      limit: opts.limit,
    })
  )
  api.fetchScanObservations.mockResolvedValue({
    scan_id: 'scan-1',
    items: [
      {
        id: 'obs-1',
        scan_id: 'scan-1',
        stage_id: 'stage-1',
        capability: 'http',
        subject_type: 'webapp',
        subject_value: 'https://example.com',
        state: 'present',
        observed_at: '2026-01-01T00:00:00Z',
      },
    ],
    total: 1,
    offset: 0,
    limit: 50,
  })
})

afterEach(async () => {
  await cleanup()
})

describe('ScanAssetsTab', () => {
  it('requests assets without observations and keeps full counts per type', async () => {
    const { getByRole, getByText } = await renderTab()

    await expect.element(getByText('all.example.com')).toBeInTheDocument()
    expect(api.fetchScanResults).toHaveBeenCalledWith(
      'scan-1',
      expect.objectContaining({
        limit: 20,
        offset: 0,
        withTotal: true,
        includeObservations: false,
      }),
      expect.anything()
    )
    expect(api.fetchScanObservations).not.toHaveBeenCalled()

    const allButton = getByRole('button', { name: /全部/ })
    const webappButton = getByRole('button', { name: /webapp/ })
    expect(allButton.element().textContent).toContain('50')
    expect(webappButton.element().textContent).toContain('30')

    await userEvent.click(webappButton)
    await vi.waitFor(() =>
      expect(api.fetchScanResults).toHaveBeenCalledWith(
        'scan-1',
        expect.objectContaining({
          type: 'webapp',
          offset: 0,
          includeObservations: false,
        }),
        expect.anything()
      )
    )
    await expect.element(getByText('webapp.example.com')).toBeInTheDocument()
    // “全部” keeps the full scope count even while filtered by type.
    expect(allButton.element().textContent).toContain('50')
    await expect.element(getByText('共 30 条')).toBeInTheDocument()
  })

  it('loads observations only after expanding and follows the type filter', async () => {
    const { getByRole, getByText } = await renderTab()

    await expect.element(getByText('all.example.com')).toBeInTheDocument()
    expect(api.fetchScanObservations).not.toHaveBeenCalled()

    await userEvent.click(getByRole('button', { name: /观测时间线/ }))
    await expect.element(getByText('https://example.com')).toBeInTheDocument()
    expect(api.fetchScanObservations).toHaveBeenCalledWith(
      'scan-1',
      expect.objectContaining({
        type: undefined,
        limit: 50,
        offset: 0,
        withTotal: true,
      }),
      expect.anything()
    )
  })

  it('resets type and page when scanId changes', async () => {
    const { getByRole, rerender, getByText } = await renderTab()
    await expect.element(getByText('all.example.com')).toBeInTheDocument()

    await userEvent.click(getByRole('button', { name: /webapp/ }))
    await vi.waitFor(() =>
      expect(api.fetchScanResults).toHaveBeenCalledWith(
        'scan-1',
        expect.objectContaining({ type: 'webapp' }),
        expect.anything()
      )
    )

    await rerender(
      <QueryClientProvider
        client={
          new QueryClient({
            defaultOptions: { queries: { retry: false } },
          })
        }
      >
        <ScanAssetsTab
          scanId='scan-2'
          assetCounts={{ webapp: 30, subdomain: 20 }}
          active={false}
        />
      </QueryClientProvider>
    )

    await vi.waitFor(() =>
      expect(api.fetchScanResults).toHaveBeenCalledWith(
        'scan-2',
        expect.objectContaining({ offset: 0, type: undefined }),
        expect.anything()
      )
    )
  })
})
