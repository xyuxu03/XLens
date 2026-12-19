/**
 * Query caching tiers.
 *
 * Every resource class (user info, lists, live dashboards, …) gets an
 * explicit staleTime/gcTime pair so behavior is predictable across screens.
 * Live resources also declare their polling interval; callers spread
 * `withQueryPolicy(...)` and may override `refetchInterval` with a function
 * for status-driven polling.
 *
 * All live policies run with `refetchIntervalInBackground: false`, so a
 * hidden tab or unfocused window never keeps polling. React Query already
 * resumes on focus/online, which is the single polling mechanism we rely on.
 */

/** Milliseconds in one second. */
export const SECOND = 1_000
/** Milliseconds in one minute. */
export const MINUTE = 60 * SECOND

export interface QueryPolicy {
  staleTime: number
  gcTime: number
  /** Static polling interval, when the resource is live. */
  refetchInterval?: number
}

export const QUERY_POLICIES = {
  /** User profile / session-scoped account info. */
  userInfo: { staleTime: 5 * MINUTE, gcTime: 30 * MINUTE },
  /** Project list (changes rarely; writes invalidate it). */
  projectList: { staleTime: 60 * SECOND, gcTime: 15 * MINUTE },
  /** Aggregated per-project scan totals. */
  projectScanTotals: { staleTime: 30 * SECOND, gcTime: 10 * MINUTE },
  /** Strategy catalog / policy presets. */
  strategyCatalog: { staleTime: 5 * MINUTE, gcTime: 30 * MINUTE },
  /** Backend capability registry. */
  capabilities: { staleTime: 60 * SECOND, gcTime: 15 * MINUTE },
  /** Dashboard overview: 12s polling. */
  dashboard: {
    staleTime: 10 * SECOND,
    gcTime: 5 * MINUTE,
    refetchInterval: 12 * SECOND,
  },
  /** System health: 15s polling. */
  systemHealth: {
    staleTime: 10 * SECOND,
    gcTime: 5 * MINUTE,
    refetchInterval: 15 * SECOND,
  },
  /** Active scan list: 9s polling while any task is live. */
  activeScanList: {
    staleTime: 5 * SECOND,
    gcTime: 5 * MINUTE,
    refetchInterval: 9 * SECOND,
  },
  /** Active scan detail: 5s polling while the task is live. */
  activeScanDetail: {
    staleTime: 3 * SECOND,
    gcTime: 5 * MINUTE,
    refetchInterval: 5 * SECOND,
  },
  /** Terminal scan detail: no polling, long cache. */
  completedScanDetail: { staleTime: 60 * SECOND, gcTime: 15 * MINUTE },
  /** Scan status tab counts (aggregated single request). */
  scanStatusCounts: { staleTime: 15 * SECOND, gcTime: 5 * MINUTE },
  /** Asset list (server paging). */
  assetList: { staleTime: 15 * SECOND, gcTime: 5 * MINUTE },
  /** Global asset type counts. */
  assetCounts: { staleTime: 30 * SECOND, gcTime: 10 * MINUTE },
  /** Endpoint list (server paging). */
  endpointList: { staleTime: 15 * SECOND, gcTime: 5 * MINUTE },
  /** Rules / templates / dictionaries. */
  ruleLibrary: { staleTime: 60 * SECOND, gcTime: 15 * MINUTE },
} as const satisfies Record<string, QueryPolicy>

export type QueryPolicyName = keyof typeof QUERY_POLICIES

/**
 * Spread into `useQuery`/`queryOptions` options. Background polling is
 * always disabled; callers that need status-driven polling override
 * `refetchInterval` after the spread.
 */
export function withQueryPolicy(policy: QueryPolicy) {
  return {
    staleTime: policy.staleTime,
    gcTime: policy.gcTime,
    refetchIntervalInBackground: false,
  }
}
