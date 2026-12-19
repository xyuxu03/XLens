import { authFetchBlob } from './auth-fetch'
import { apiUrl } from './base-url'
import { request, type RequestOptions } from './http'

/** List scans (GET /scans) — bare array. */
export function fetchListScans(
  params?: Api.Scan.ListScansParams,
  options?: RequestOptions
) {
  return request<Api.Scan.Scan[]>({
    url: '/scans',
    params,
    signal: options?.signal,
  })
}

/** List scans with a total envelope for server-driven paging. */
export function fetchListScansPaged(
  params?: Api.Scan.ListScansParams,
  options?: RequestOptions
) {
  return request<Api.Common.Paginated<Api.Scan.Scan>>({
    url: '/scans',
    params: { ...params, with_total: '1' },
    signal: options?.signal,
  })
}

function requestStatus(error: unknown): number | undefined {
  if (!error || typeof error !== 'object') return undefined
  const candidate = error as {
    status?: number
    response?: { status?: number }
  }
  return candidate.response?.status ?? candidate.status
}

const LEGACY_STATUS_FILTERS = [
  'running',
  'pending',
  'completed',
  'failed',
  'paused',
  'cancelled',
  'pausing',
  'cancelling',
] as const

/**
 * Compatibility fallback for older servers without /scans/status-counts:
 * derive the same map from bounded list totals (one request per status).
 */
export async function fetchScanStatusCountsLegacy(
  projectId?: string,
  options?: RequestOptions
): Promise<Api.Scan.StatusCounts> {
  const base = {
    project_id: projectId || undefined,
    limit: 1,
    offset: 0,
    with_total: true,
  }
  const [allPage, ...pages] = await Promise.all([
    fetchListScansPaged(base, options),
    ...LEGACY_STATUS_FILTERS.map((status) =>
      fetchListScansPaged({ ...base, status }, options)
    ),
  ])
  const counts: Api.Scan.StatusCounts = {
    all: allPage.total ?? 0,
    running: 0,
    pending: 0,
    completed: 0,
    failed: 0,
    paused: 0,
    cancelled: 0,
  }
  LEGACY_STATUS_FILTERS.forEach((status, index) => {
    counts[status] = pages[index]?.total ?? 0
  })
  return counts
}

/**
 * Per-status task totals (GET /scans/status-counts) in one request.
 * The optional project scope matches the list filter; missing fields default
 * to 0 on the client. Older servers fall back to list totals on 404/405/501.
 */
export async function fetchScanStatusCounts(
  projectId?: string,
  options?: RequestOptions
): Promise<Api.Scan.StatusCounts> {
  try {
    return await request<Api.Scan.StatusCounts>({
      url: '/scans/status-counts',
      params: projectId ? { project_id: projectId } : undefined,
      signal: options?.signal,
    })
  } catch (error) {
    const status = requestStatus(error)
    if (status === 404 || status === 405 || status === 501) {
      return fetchScanStatusCountsLegacy(projectId, options)
    }
    throw error
  }
}

/** Scan detail with stages. */
export function fetchGetScan(id: string, options?: RequestOptions) {
  return request<Api.Scan.ScanDetail>({
    url: `/scans/${id}`,
    signal: options?.signal,
  })
}

type ScanDetailSummaryRaw = Partial<Api.Scan.ScanDetailSummary> & {
  scan?: Partial<Api.Scan.ScanSummaryHeader>
  [key: string]: unknown
}

function asNumber(value: unknown): number | undefined {
  return typeof value === 'number' && Number.isFinite(value) ? value : undefined
}

function asStringArray(value: unknown): string[] | undefined {
  if (!Array.isArray(value)) return undefined
  return value.filter((item): item is string => typeof item === 'string')
}

/**
 * Normalize GET /scans/:id?view=summary. New servers return the summary
 * envelope; older servers ignore `view` and return the flat ScanDetail, which
 * is adapted here so callers always see one shape.
 */
export function normalizeScanDetailSummary(
  input: unknown
): Api.Scan.ScanDetailSummary {
  const raw = (input ?? {}) as ScanDetailSummaryRaw
  const nested =
    raw.scan && typeof raw.scan === 'object'
      ? (raw.scan as Partial<Api.Scan.ScanSummaryHeader> & {
          targets?: string[]
          target_count?: number
          target_preview?: string[]
          allowed_actions?: string[]
          stages?: Api.Scan.Stage[]
        })
      : null
  const headerSource = (nested ??
    raw) as Partial<Api.Scan.ScanSummaryHeader> & {
    targets?: string[]
    target_count?: number
    target_preview?: string[]
    allowed_actions?: string[]
    stages?: Api.Scan.Stage[]
  }
  const legacyTargets = asStringArray(headerSource.targets) ?? []
  const header: Api.Scan.ScanSummaryHeader = {
    id: String(headerSource.id ?? ''),
    seq: asNumber(headerSource.seq) ?? 0,
    project_id: String(headerSource.project_id ?? ''),
    target_set_id: String(headerSource.target_set_id ?? ''),
    batch_id: headerSource.batch_id,
    schedule_id: headerSource.schedule_id,
    name: headerSource.name,
    pipeline: String(headerSource.pipeline ?? ''),
    status: headerSource.status ?? 'pending',
    progress: headerSource.progress ?? {
      total_jobs: 0,
      queued: 0,
      leased: 0,
      running: 0,
      done: 0,
      failed: 0,
      cancelled: 0,
      findings: 0,
    },
    error: headerSource.error,
    created_at: String(headerSource.created_at ?? ''),
    started_at: headerSource.started_at,
    finished_at: headerSource.finished_at,
  }
  const stages = Array.isArray(raw.stages)
    ? (raw.stages as Api.Scan.Stage[])
    : Array.isArray(headerSource.stages)
      ? (headerSource.stages as Api.Scan.Stage[])
      : []
  const preview =
    asStringArray(raw.target_preview) ??
    asStringArray(headerSource.target_preview) ??
    legacyTargets.slice(0, 3)
  const targetCount =
    asNumber(raw.target_count) ??
    asNumber(headerSource.target_count) ??
    legacyTargets.length
  const allowedActions =
    asStringArray(raw.allowed_actions) ??
    asStringArray(headerSource.allowed_actions)

  return {
    scan: header,
    stages,
    target_count: targetCount,
    target_preview: preview,
    allowed_actions: allowedActions,
  }
}

/** Lightweight detail summary (GET /scans/:id?view=summary). */
export async function fetchGetScanSummary(
  id: string,
  options?: RequestOptions
): Promise<Api.Scan.ScanDetailSummary> {
  const data = await request<unknown>({
    url: `/scans/${id}`,
    params: { view: 'summary' },
    signal: options?.signal,
  })
  return normalizeScanDetailSummary(data)
}

/** New-asset diff of a scan (legacy bounded preview shape). */
export function fetchScanDiff(id: string, options?: RequestOptions) {
  return request<Api.Scan.ScanDiff>({
    url: `/scans/${id}/diff`,
    signal: options?.signal,
  })
}

export type ScanDiffPagedParams = {
  limit?: number
  offset?: number
  type?: string
}

/** True when the diff payload is the paged projection (not the legacy one). */
export function isPagedScanDiff(
  value: unknown
): value is Api.Scan.ScanDiffPaged {
  if (!value || typeof value !== 'object') return false
  const obj = value as Record<string, unknown>
  return (
    typeof obj.scope_total === 'number' ||
    typeof obj.has_more === 'boolean' ||
    (typeof obj.offset === 'number' && typeof obj.limit === 'number')
  )
}

function diffRequestStatus(error: unknown): number | undefined {
  if (!error || typeof error !== 'object') return undefined
  const candidate = error as {
    status?: number
    response?: { status?: number }
    code?: string
  }
  return candidate.response?.status ?? candidate.status
}

/**
 * Adapt the legacy bounded ScanDiff into the paged contract for older servers
 * that ignore `view=paged` (or answer 404/501). Filtering and slicing happen
 * client-side; aggregate `by_type`/`total` stay authoritative when present.
 */
export function normalizeLegacyDiffPaged(
  legacy: Api.Scan.ScanDiff,
  params: ScanDiffPagedParams = {}
): Api.Scan.ScanDiffPaged {
  const limit = params.limit ?? 20
  const offset = Math.max(0, params.offset ?? 0)
  const assetType = params.type ?? legacy.asset_type ?? ''
  const allAssets = Array.isArray(legacy.assets) ? legacy.assets : []
  const byType = legacy.by_type ?? {}
  const filtered = assetType
    ? allAssets.filter((asset) => asset.type === assetType)
    : allAssets
  const scopeTotal =
    asNumber(legacy.total) ?? Math.max(allAssets.length, sumRecord(byType))
  const typeTotal = assetType
    ? (asNumber(byType[assetType]) ?? filtered.length)
    : scopeTotal
  const page = filtered.slice(offset, offset + limit)
  const hasMore = offset + page.length < typeTotal
  const legacyIncluded = asNumber(legacy.included) ?? allAssets.length
  return {
    scan_id: legacy.scan_id,
    since: legacy.since,
    asset_type: assetType || undefined,
    total: typeTotal,
    scope_total: scopeTotal,
    by_type: byType,
    assets: page,
    offset,
    limit,
    included: page.length,
    has_more: hasMore,
    truncated: hasMore || (legacy.truncated ?? typeTotal > legacyIncluded),
  }
}

function sumRecord(record: Record<string, number>): number {
  return Object.values(record).reduce(
    (sum, value) => sum + (typeof value === 'number' ? value : 0),
    0
  )
}

/**
 * Server-paged diff (GET /scans/:id/diff?view=paged&limit&offset&type).
 * Falls back to the legacy endpoint when the server does not know `view` or
 * the endpoint is absent.
 */
export async function fetchScanDiffPaged(
  id: string,
  opts: ScanDiffPagedParams = {},
  options?: RequestOptions
): Promise<Api.Scan.ScanDiffPaged> {
  const limit = opts.limit ?? 20
  const offset = Math.max(0, opts.offset ?? 0)
  const assetType = opts.type || undefined
  try {
    const data = await request<Api.Scan.ScanDiffPaged | Api.Scan.ScanDiff>({
      url: `/scans/${id}/diff`,
      params: {
        view: 'paged',
        limit,
        offset,
        ...(assetType ? { type: assetType } : {}),
      },
      signal: options?.signal,
    })
    if (isPagedScanDiff(data)) return data
    return normalizeLegacyDiffPaged(data, { limit, offset, type: assetType })
  } catch (error) {
    const status = diffRequestStatus(error)
    if (status === 404 || status === 405 || status === 501) {
      const legacy = await fetchScanDiff(id, { signal: options?.signal })
      return normalizeLegacyDiffPaged(legacy, {
        limit,
        offset,
        type: assetType,
      })
    }
    throw error
  }
}

/** Export the scan report (md | json | html) as a Blob via authFetch. */
export function fetchExportScanReport(
  id: string,
  format: 'md' | 'json' | 'html'
) {
  return authFetchBlob(
    apiUrl(`/scans/${encodeURIComponent(id)}/report`, { format })
  )
}

/** Create a scan (202 when expansion confirmation is required). */
export function fetchCreateScan(data: Api.Scan.CreateScanRequest) {
  return request<Api.Scan.CreateScanResult>({
    url: '/scans',
    method: 'post',
    data,
  })
}

/** Start a discovery run (ADR 0009); 202 when confirmation is required. */
export function fetchCreateDiscovery(data: Api.Scan.CreateScanRequest) {
  return request<Api.Scan.CreateScanResult>({
    url: '/discoveries',
    method: 'post',
    data,
  })
}

export function fetchCreateBatch(data: Api.Scan.CreateBatchRequest) {
  return request<Api.Scan.BatchView>({
    url: '/batches',
    method: 'post',
    data,
  })
}

/** Estimate expansion (POST /scans/estimate). */
export function fetchEstimateScan(data: Api.Scan.CreateScanRequest) {
  return request<Api.Scan.CreateScanResult>({
    url: '/scans/estimate',
    method: 'post',
    data,
  })
}

/** Per-type counts + aggregate progress for a scan. */
export function fetchScanSummary(id: string, options?: RequestOptions) {
  return request<Api.Scan.ScanSummary>({
    url: `/scans/${id}/summary`,
    signal: options?.signal,
  })
}

/** Batch lifecycle actions; each item reports its own result. */
export function fetchBatchScans(data: Api.Scan.BatchScansRequest) {
  return request<Api.Scan.BatchScansResponse>({
    url: '/scans/batch',
    method: 'post',
    data,
  })
}

export function fetchPauseScan(id: string, mode: Api.Scan.PauseMode = 'drain') {
  return request<{ status: string }>({
    url: `/scans/${id}/pause`,
    method: 'post',
    data: { mode },
  })
}

export function fetchResumeScan(id: string) {
  return request<{ status: string }>({
    url: `/scans/${id}/resume`,
    method: 'post',
  })
}

export function fetchCancelScan(id: string) {
  return request<{ status: string }>({
    url: `/scans/${id}/cancel`,
    method: 'post',
  })
}

/** Delete a scan (terminal scans only; discovered assets stay). */
export function fetchDeleteScan(id: string) {
  return request<null>({ url: `/scans/${id}`, method: 'delete' })
}

export function fetchRetryScan(id: string) {
  return request<{ status: string }>({
    url: `/scans/${id}/retry`,
    method: 'post',
  })
}

export function fetchRestartScan(id: string) {
  return request<Api.Scan.CreateScanResult>({
    url: `/scans/${encodeURIComponent(id)}/restart`,
    method: 'post',
  })
}

/**
 * Scan results (assets + observations) with per-tab server-side paging.
 * Pass a type and withTotal so the backend filters/counts server-side.
 */
export function fetchScanResults(
  id: string,
  opts: {
    type?: string
    limit?: number
    offset?: number
    withTotal?: boolean
    /** false sends include_observations=0 so the asset page skips the timeline */
    includeObservations?: boolean
  } = {},
  options?: RequestOptions
) {
  const {
    type: assetType,
    limit = 200,
    offset = 0,
    withTotal = false,
    includeObservations,
  } = opts
  return request<Api.Scan.ScanResults>({
    url: `/scans/${id}/results`,
    params: {
      limit,
      offset,
      ...(assetType ? { type: assetType } : {}),
      ...(withTotal ? { with_total: '1' } : {}),
      ...(includeObservations === false
        ? { include_observations: '0' }
        : includeObservations === true
          ? { include_observations: '1' }
          : {}),
    },
    signal: options?.signal,
  })
}

export type ScanObservationsParams = {
  type?: string
  limit?: number
  offset?: number
  /** exclusive cursor (reserved for chronological history paging) */
  before?: string
  /** request the authoritative filtered total */
  withTotal?: boolean
}

/**
 * Normalize GET /scans/:id/observations: accepts the `{items,total?}` envelope
 * and a bare array so mixed-version servers are handled uniformly.
 */
export function normalizeObservationList(
  raw: unknown,
  fallback: {
    scanId?: string
    type?: string
    limit?: number
    offset?: number
  } = {}
): Api.Scan.ObservationList {
  if (Array.isArray(raw)) {
    return {
      scan_id: fallback.scanId,
      subject_type: fallback.type,
      items: raw as Api.Observation.Observation[],
      total: undefined,
      offset: fallback.offset ?? 0,
      limit: fallback.limit ?? raw.length,
    }
  }
  const obj =
    raw && typeof raw === 'object' ? (raw as Record<string, unknown>) : {}
  const items = Array.isArray(obj.items)
    ? (obj.items as Api.Observation.Observation[])
    : Array.isArray(obj.observations)
      ? (obj.observations as Api.Observation.Observation[])
      : []
  return {
    scan_id: typeof obj.scan_id === 'string' ? obj.scan_id : fallback.scanId,
    subject_type:
      typeof obj.subject_type === 'string' ? obj.subject_type : fallback.type,
    items,
    total: asNumber(obj.total),
    offset: asNumber(obj.offset) ?? fallback.offset ?? 0,
    limit: asNumber(obj.limit) ?? fallback.limit ?? items.length,
  }
}

/** Independent observation timeline (GET /scans/:id/observations). */
export async function fetchScanObservations(
  id: string,
  opts: ScanObservationsParams = {},
  options?: RequestOptions
): Promise<Api.Scan.ObservationList> {
  const { type, limit = 200, offset = 0, before, withTotal = false } = opts
  const params: Record<string, string | number> = { limit, offset }
  if (type) params.type = type
  if (before) params.before = before
  if (withTotal) params.with_total = '1'
  const data = await request<unknown>({
    url: `/scans/${id}/observations`,
    params,
    signal: options?.signal,
  })
  return normalizeObservationList(data, { scanId: id, type, limit, offset })
}

/** Raw input targets of a scan's target set. */
export function fetchScanTargets(
  id: string,
  limit = 200,
  from = 0,
  options?: RequestOptions
) {
  return request<Api.Scan.TargetSetView>({
    url: `/scans/${id}/targets`,
    params: { limit, from },
    signal: options?.signal,
  })
}
