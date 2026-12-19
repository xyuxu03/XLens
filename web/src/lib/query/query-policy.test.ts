import { describe, expect, it } from 'vitest'
import { QUERY_POLICIES, withQueryPolicy } from './query-policy'

describe('query policies', () => {
  it('uses the documented stale/gc tiers', () => {
    expect(QUERY_POLICIES.userInfo).toMatchObject({
      staleTime: 5 * 60_000,
      gcTime: 30 * 60_000,
    })
    expect(QUERY_POLICIES.projectList).toMatchObject({
      staleTime: 60_000,
      gcTime: 15 * 60_000,
    })
    expect(QUERY_POLICIES.strategyCatalog).toMatchObject({
      staleTime: 5 * 60_000,
      gcTime: 30 * 60_000,
    })
    expect(QUERY_POLICIES.capabilities).toMatchObject({
      staleTime: 60_000,
      gcTime: 15 * 60_000,
    })
    expect(QUERY_POLICIES.dashboard.refetchInterval).toBe(12_000)
    expect(QUERY_POLICIES.systemHealth.refetchInterval).toBe(15_000)
    expect(QUERY_POLICIES.activeScanList.refetchInterval).toBe(9_000)
    expect(QUERY_POLICIES.activeScanDetail.refetchInterval).toBe(5_000)
    expect(QUERY_POLICIES.completedScanDetail.staleTime).toBe(60_000)
  })

  it('never polls background tabs', () => {
    for (const policy of Object.values(QUERY_POLICIES)) {
      expect(withQueryPolicy(policy).refetchIntervalInBackground).toBe(false)
    }
  })
})
