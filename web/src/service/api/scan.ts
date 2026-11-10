import { request } from '../request';

/** list scans (GET /scans) — bare array */
export function fetchListScans(params?: Api.Scan.ListScansParams) {
  return request<Api.Scan.Scan[]>({ url: '/scans', params });
}

/** list scans with a total envelope (GET /scans?with_total=1) for server-driven paging */
export function fetchListScansPaged(params?: Api.Scan.ListScansParams) {
  return request<{ items: Api.Scan.Scan[]; total: number; offset: number; limit: number }>({
    url: '/scans',
    params: { ...params, with_total: '1' }
  });
}

/** get scan detail with stages (GET /scans/:id → service.ScanDetail) */
export function fetchGetScan(id: string) {
  return request<Api.Scan.ScanDetail>({ url: `/scans/${id}` });
}

/** new-asset diff of a scan (GET /scans/:id/diff → service.ScanDiff) */
export function fetchScanDiff(id: string) {
  return request<Api.Scan.ScanDiff>({ url: `/scans/${id}/diff` });
}

/** export scan report (GET /scans/:id/report?format=md|json|html) as a Blob */
export function fetchExportScanReport(id: string, format: 'md' | 'json' | 'html') {
  return request<Blob, 'blob'>({
    url: `/scans/${encodeURIComponent(id)}/report`,
    params: { format },
    responseType: 'blob'
  });
}

/** create scan (POST /scans → CreateScanResult; 202 when confirmation required) */
export function fetchCreateScan(data: Api.Scan.CreateScanRequest) {
  return request<Api.Scan.CreateScanResult>({ url: '/scans', method: 'post', data });
}

/** start a discovery run (POST /discoveries, ADR 0009; 202 when confirmation required) */
export function fetchCreateDiscovery(data: Api.Scan.CreateScanRequest) {
  return request<Api.Scan.CreateScanResult>({ url: '/discoveries', method: 'post', data });
}

/** create a multi-target batch (POST /batches): one independent scan per target */
export function fetchCreateBatch(data: Api.Scan.CreateBatchRequest) {
  return request<Api.Scan.BatchView>({ url: '/batches', method: 'post', data });
}

/** get batch detail with child scans (GET /batches/:id) */
export function fetchGetBatch(id: string) {
  return request<Api.Scan.BatchView>({ url: `/batches/${encodeURIComponent(id)}` });
}

/** aggregated per-type asset counts across a batch (GET /batches/:id/results) */
export function fetchBatchResults(id: string) {
  return request<Api.Scan.BatchResults>({ url: `/batches/${encodeURIComponent(id)}/results` });
}

/** stop every non-terminal scan in a batch (POST /batches/:id/stop) */
export function fetchStopBatch(id: string) {
  return request<Api.Scan.BatchView>({ url: `/batches/${encodeURIComponent(id)}/stop`, method: 'post' });
}

/** list discovery runs (GET /discoveries) — bare array */
export function fetchListDiscoveries(params?: { project_id?: string; limit?: number }) {
  return request<Api.Scan.Scan[]>({ url: '/discoveries', params });
}

/** estimate scan (POST /scans/estimate with CreateScanRequest body) */
export function fetchEstimateScan(data: Api.Scan.CreateScanRequest) {
  return request<Api.Scan.CreateScanResult>({ url: '/scans/estimate', method: 'post', data });
}

/** exact per-type counts + aggregate progress for a scan (GET /scans/:id/summary) */
export function fetchScanSummary(id: string) {
  return request<Api.Scan.ScanSummary>({ url: `/scans/${id}/summary` });
}

/** batch lifecycle actions (POST /scans/batch); each item reports its own result */
export function fetchBatchScans(data: Api.Scan.BatchScansRequest) {
  return request<Api.Scan.BatchScansResponse>({ url: '/scans/batch', method: 'post', data });
}

/** pause scan (POST /scans/:id/pause) */
export function fetchPauseScan(id: string, mode: Api.Scan.PauseMode = 'drain') {
  return request<{ status: string }>({ url: `/scans/${id}/pause`, method: 'post', data: { mode } });
}

/** resume scan (POST /scans/:id/resume) */
export function fetchResumeScan(id: string) {
  return request<{ status: string }>({ url: `/scans/${id}/resume`, method: 'post' });
}

/** cancel scan (POST /scans/:id/cancel) */
export function fetchCancelScan(id: string) {
  return request<{ status: string }>({ url: `/scans/${id}/cancel`, method: 'post' });
}

/** delete scan (DELETE /scans/:id) — terminal scans only; assets stay */
export function fetchDeleteScan(id: string) {
  return request<null>({ url: `/scans/${id}`, method: 'delete' });
}

/** retry scan (POST /scans/:id/retry) — re-queues failed jobs */
export function fetchRetryScan(id: string) {
  return request<{ status: string }>({ url: `/scans/${id}/retry`, method: 'post' });
}

export function fetchRestartScan(id: string) {
  return request<Api.Scan.CreateScanResult>({ url: `/scans/${encodeURIComponent(id)}/restart`, method: 'post' });
}

/** append stage (POST /scans/:id/append_stage) */
export function fetchAppendStage(id: string, stage: Partial<Api.Scan.Stage>) {
  return request<{ status: string }>({ url: `/scans/${id}/append_stage`, method: 'post', data: stage });
}

/** scan results: assets + observations (GET /scans/:id/results).
 *  Per-tab pagination: pass type + offset + with_total so the backend filters
 *  server-side (the old single-shot limit=500 silently dropped everything
 *  past the value-sorted 500th row, hiding subdomains/webapps/vulns). */
export function fetchScanResults(
  id: string,
  opts: { type?: string; limit?: number; offset?: number; withTotal?: boolean } = {}
) {
  const { type: assetType, limit = 200, offset = 0, withTotal = false } = opts;
  return request<Api.Scan.ScanResults>({
    url: `/scans/${id}/results`,
    params: { limit, offset, ...(assetType ? { type: assetType } : {}), ...(withTotal ? { with_total: '1' } : {}) }
  });
}

/** The scan's input target set (raw operator-entered targets). */
export function fetchScanTargets(id: string, limit = 200) {
  return request<Api.Scan.TargetSetView>({ url: `/scans/${id}/targets`, params: { limit } });
}
