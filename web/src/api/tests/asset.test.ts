import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import {
  fetchAllAssets,
  fetchAssetTypeCountsFiltered,
  fetchBulkDeleteAssets,
  fetchGetAssetGraph,
  fetchListAssetsPaged,
  fetchUpdateAssetTags,
} from '../asset'
import { clearStoredSession } from '../auth-session'
import { restoreNetworkMock, useNetworkMock } from './network'

describe('asset API contracts', () => {
  beforeEach(() => {
    clearStoredSession()
  })

  afterEach(() => {
    restoreNetworkMock()
    clearStoredSession()
  })

  it('iterates every page for a complete export', async () => {
    const firstPage = Array.from({ length: 1000 }, (_, index) => ({
      id: `asset-${index}`,
    })) as Api.Asset.Asset[]
    let call = 0

    const calls = useNetworkMock(() => {
      call += 1
      return {
        data:
          call === 1
            ? { items: firstPage, total: 1002, limit: 1000, offset: 0 }
            : {
                items: [{ id: 'asset-1000' }, { id: 'asset-1001' }],
                total: 1002,
                limit: 1000,
                offset: 1000,
              },
      }
    })

    const assets = await fetchAllAssets({
      project_id: 'project-1',
      search: 'example',
    })

    expect(assets).toHaveLength(1002)
    expect(calls).toHaveLength(2)
    expect(calls[0]).toMatchObject({
      url: '/assets',
      params: {
        project_id: 'project-1',
        search: 'example',
        limit: 1000,
        offset: 0,
        with_total: 1,
      },
    })
    expect(calls[1]).toMatchObject({
      url: '/assets',
      params: {
        project_id: 'project-1',
        search: 'example',
        limit: 1000,
        offset: 1000,
        with_total: 1,
      },
    })
  })

  it('throws instead of exporting partial data when a page fails', async () => {
    const calls = useNetworkMock(() => ({
      status: 503,
      data: { error: 'asset store unavailable' },
    }))

    await expect(fetchAllAssets()).rejects.toThrow('asset store unavailable')
    expect(calls).toHaveLength(1)
  })

  it('requests a paged asset list with with_total', async () => {
    const page: Api.Asset.AssetsPage = {
      items: [],
      total: 0,
      limit: 20,
      offset: 40,
    }
    const calls = useNetworkMock(() => ({ data: page }))

    const result = await fetchListAssetsPaged({
      type: 'subdomain,domain',
      project_id: 'project-1',
      search: 'example',
      severity: 'high',
      status_code: '403',
      auth_required: 'true',
      attr_title: 'admin',
      limit: 20,
      offset: 40,
    })

    expect(calls[0]).toMatchObject({
      url: '/assets',
      params: {
        type: 'subdomain,domain',
        project_id: 'project-1',
        search: 'example',
        severity: 'high',
        status_code: '403',
        auth_required: 'true',
        attr_title: 'admin',
        limit: 20,
        offset: 40,
        with_total: 1,
      },
    })
    expect(result).toEqual(page)
  })

  it('fetches filtered type counts for the dimension tabs', async () => {
    const counts = { webapp: 6, url: 6, endpoint: 6, subdomain: 1 }
    const calls = useNetworkMock(() => ({ data: counts }))

    const result = await fetchAssetTypeCountsFiltered({
      project_id: 'project-1',
      source: 'js_domain',
    })

    expect(calls[0]).toMatchObject({
      url: '/assets/counts',
      params: { project_id: 'project-1', source: 'js_domain' },
    })
    expect(result).toEqual(counts)
  })

  it('posts tag additions and removals', async () => {
    const calls = useNetworkMock(() => ({ data: { id: 'asset-1' } }))

    await fetchUpdateAssetTags('asset-1', ['待测试'], ['入口'])

    expect(calls[0]).toMatchObject({
      url: '/assets/tags',
      method: 'post',
      data: { id: 'asset-1', add: ['待测试'], remove: ['入口'] },
    })
  })

  it('posts bulk delete ids and returns the deleted count', async () => {
    const calls = useNetworkMock(() => ({ data: { deleted: 2 } }))

    const result = await fetchBulkDeleteAssets(['asset-1', 'asset-2'])

    expect(calls[0]).toMatchObject({
      url: '/assets/bulk-delete',
      method: 'post',
      data: { ids: ['asset-1', 'asset-2'] },
    })
    expect(result).toEqual({ deleted: 2 })
  })

  it('fetches the asset graph by id', async () => {
    const graph: Api.Asset.AssetGraph = {
      asset: { id: 'asset-1' } as Api.Asset.Asset,
      edges: [],
      peers: [],
    }
    const calls = useNetworkMock(() => ({ data: graph }))

    const result = await fetchGetAssetGraph('asset-1')

    expect(calls[0]).toMatchObject({ url: '/assets/asset-1/graph' })
    expect(result).toEqual(graph)
  })
})
