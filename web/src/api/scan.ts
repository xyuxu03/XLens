import { authFetchBlob } from './auth-fetch'
import { apiUrl } from './base-url'
import { request } from './http'

/** List scans (GET /scans) — bare array. */
export function fetchListScans(params?: Api.Scan.ListScansParams) {
  return request<Api.Scan.Scan[]>({ url: '/scans', params })
}

/** List scans with a total envelope for server-driven paging. */
export function fetchListScansPaged(params?: Api.Scan.ListScansParams) {
  return request<Api.Common.Paginated<Api.Scan.Scan>>({
    url: '/scans',
    params: { ...params, with_total: '1' },
  })
}

/** Scan detail with stages. */
export function fetchGetScan(id: string) {
  return request<Api.Scan.ScanDetail>({ url: `/scans/${id}` })
}

/** New-asset diff of a scan. */
export function fetchScanDiff(id: string) {
  return request<Api.Scan.ScanDiff>({ url: `/scans/${id}/diff` })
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

/** List batches (GET /batches?project_id&limit&offset). */
export function fetchListBatches(params?: {
  project_id?: string
  limit?: number
  offset?: number
}) {
  return request<Api.Scan.BatchList>({ url: '/batches', params })
}

export function fetchGetBatch(id: string) {
  return request<Api.Scan.BatchView>({
    url: `/batches/${encodeURIComponent(id)}`,
  })
}

export function fetchBatchResults(id: string) {
  return request<Api.Scan.BatchResults>({
    url: `/batches/${encodeURIComponent(id)}/results`,
  })
}

export function fetchStopBatch(id: string) {
  return request<Api.Scan.BatchView>({
    url: `/batches/${encodeURIComponent(id)}/stop`,
    method: 'post',
  })
}

/** List discovery runs (GET /discoveries) — bare array. */
export function fetchListDiscoveries(params?: {
  project_id?: string
  limit?: number
}) {
  return request<Api.Scan.Scan[]>({ url: '/discoveries', params })
}

export function fetchGetDiscovery(id: string) {
  return request<Api.Scan.ScanDetail>({
    url: `/discoveries/${encodeURIComponent(id)}`,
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
export function fetchScanSummary(id: string) {
  return request<Api.Scan.ScanSummary>({ url: `/scans/${id}/summary` })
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

export function fetchAppendStage(id: string, stage: Partial<Api.Scan.Stage>) {
  return request<{ status: string }>({
    url: `/scans/${id}/append_stage`,
    method: 'post',
    data: stage,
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
  } = {}
) {
  const { type: assetType, limit = 200, offset = 0, withTotal = false } = opts
  return request<Api.Scan.ScanResults>({
    url: `/scans/${id}/results`,
    params: {
      limit,
      offset,
      ...(assetType ? { type: assetType } : {}),
      ...(withTotal ? { with_total: '1' } : {}),
    },
  })
}

/** Raw input targets of a scan's target set. */
export function fetchScanTargets(id: string, limit = 200, from = 0) {
  return request<Api.Scan.TargetSetView>({
    url: `/scans/${id}/targets`,
    params: { limit, from },
  })
}
