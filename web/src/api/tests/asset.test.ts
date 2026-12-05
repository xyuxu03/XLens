import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import {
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
