import { queryOptions } from '@tanstack/react-query'
import {
  fetchListAssetsPaged,
  fetchListProjects,
  fetchListScansPaged,
  fetchProjectScanCounts,
  fetchScanStatusCounts,
  queryKeys,
} from '@/api'
import { QUERY_POLICIES, withQueryPolicy } from './query-policy'

/**
 * Reusable query option factories.
 *
 * Screens use these directly (or spread/override them for status-driven
 * polling), and navigation prefetch helpers reuse the exact same keys so a
 * hovered page opens from cache.
 */

export function projectListOptions() {
  return queryOptions({
    queryKey: queryKeys.projects.list(),
    queryFn: ({ signal }) => fetchListProjects({ signal }),
    ...withQueryPolicy(QUERY_POLICIES.projectList),
  })
}

export function projectScanCountsOptions() {
  return queryOptions({
    queryKey: queryKeys.projects.scanCounts(),
    queryFn: ({ signal }) => fetchProjectScanCounts({ signal }),
    ...withQueryPolicy(QUERY_POLICIES.projectScanTotals),
  })
}

export function scanStatusCountsOptions(projectId?: string) {
  return queryOptions({
    queryKey: queryKeys.scans.statusCounts(projectId),
    queryFn: ({ signal }) => fetchScanStatusCounts(projectId, { signal }),
    ...withQueryPolicy(QUERY_POLICIES.scanStatusCounts),
  })
}

/** Default first page of the scan list; matches the route's default search. */
const DEFAULT_SCAN_LIST_PARAMS: Api.Scan.ListScansParams = {
  limit: 10,
  offset: 0,
  with_total: true,
}

export function scanListOptions(
  params: Api.Scan.ListScansParams = DEFAULT_SCAN_LIST_PARAMS
) {
  return queryOptions({
    queryKey: queryKeys.scans.list(params),
    queryFn: ({ signal }) => fetchListScansPaged(params, { signal }),
    ...withQueryPolicy(QUERY_POLICIES.activeScanList),
    // Prefetches never poll; the mounted screen overrides this.
    refetchInterval: false,
  })
}

/** Default first page of the asset list (站点 dimension, page size 20). */
const DEFAULT_ASSET_LIST_PARAMS: Api.Asset.AssetQuery = {
  type: 'webapp',
  limit: 20,
  offset: 0,
}

export function assetListOptions(
  params: Api.Asset.AssetQuery = DEFAULT_ASSET_LIST_PARAMS
) {
  return queryOptions({
    queryKey: queryKeys.assets.list(params),
    queryFn: ({ signal }) => fetchListAssetsPaged(params, { signal }),
    ...withQueryPolicy(QUERY_POLICIES.assetList),
  })
}
