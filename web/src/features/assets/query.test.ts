import { queryKeys } from '@/api'
import { describe, expect, it } from 'vitest'
import { assetListPlaceholderData, sameAssetScope } from './query'

const baseParams: Api.Asset.AssetQuery = {
  project_id: 'project-1',
  type: 'webapp',
  search: 'example',
  limit: 20,
  offset: 0,
}

const previousPage: Api.Asset.AssetsPage = {
  items: [],
  total: 0,
  limit: 20,
  offset: 0,
}

describe('sameAssetScope', () => {
  it('keeps data across pagination changes', () => {
    expect(
      sameAssetScope(baseParams, { ...baseParams, limit: 50, offset: 100 })
    ).toBe(true)
  })

  it('drops data when project, dimension or filters change', () => {
    expect(
      sameAssetScope(baseParams, { ...baseParams, project_id: 'project-2' })
    ).toBe(false)
    expect(sameAssetScope(baseParams, { ...baseParams, type: 'ip' })).toBe(
      false
    )
    expect(sameAssetScope(baseParams, { ...baseParams, search: 'other' })).toBe(
      false
    )
  })
})

describe('assetListPlaceholderData', () => {
  it('reuses the previous page for the same scope', () => {
    const placeholder = assetListPlaceholderData({
      ...baseParams,
      offset: 20,
    })

    expect(
      placeholder(previousPage, {
        queryKey: queryKeys.assets.list(baseParams),
      } as unknown as Parameters<typeof placeholder>[1])
    ).toBe(previousPage)
  })

  it('returns undefined when switching project so old rows never leak', () => {
    const placeholder = assetListPlaceholderData({
      ...baseParams,
      project_id: 'project-2',
    })

    expect(
      placeholder(previousPage, {
        queryKey: queryKeys.assets.list(baseParams),
      } as unknown as Parameters<typeof placeholder>[1])
    ).toBeUndefined()
  })
})
