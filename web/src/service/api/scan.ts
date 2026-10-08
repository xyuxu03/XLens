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

/** list discovery runs (GET /discoveries) — bare array */
export function fetchListDiscoveries(params?: { project_id?: string; limit?: number }) {
  return request<Api.Scan.Scan[]>({ url: '/discoveries', params });
}

/** estimate scan (POST /scans/:id/estimate with CreateScanRequest body) */
export function fetchEstimateScan(data: Api.Scan.CreateScanRequest) {
  return request<Api.Scan.CreateScanResult>({ url: '/scans/_/estimate', method: 'post', data });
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

/** append stage (POST /scans/:id/append_stage) */
export function fetchAppendStage(id: string, stage: Partial<Api.Scan.Stage>) {
  return request<{ status: string }>({ url: `/scans/${id}/append_stage`, method: 'post', data: stage });
}

/** scan results: assets + observations (GET /scans/:id/results) */
export function fetchScanResults(id: string, limit = 500) {
  return request<Api.Scan.ScanResults>({ url: `/scans/${id}/results`, params: { limit } });
}

/** The scan's input target set (raw operator-entered targets). */
export function fetchScanTargets(id: string, limit = 200) {
  return request<Api.Scan.TargetSetView>({ url: `/scans/${id}/targets`, params: { limit } });
}
