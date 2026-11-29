import { request } from './http'

/** GitHub code-leak search. */
export function fetchGitHubSearch(q: string, limit = 30) {
  return request<Api.Intel.GitHubResult>({
    url: '/intel/github/search',
    params: { q, limit },
  })
}

export function fetchGitHubStatus() {
  return request<{ configured: boolean }>({
    url: '/intel/github/status',
  })
}

/** NVD CVE search. */
export function fetchCVESearch(q: string, limit = 30) {
  return request<Api.Intel.CVEResult>({
    url: '/intel/cve/search',
    params: { q, limit },
  })
}

/** Scheduled intelligence monitors. */
export function fetchIntelMonitors() {
  return request<{ items: Api.Intel.Monitor[] }>({ url: '/intel/monitors' })
}

export function fetchIntelMonitor(id: string) {
  return request<Api.Intel.Monitor>({
    url: `/intel/monitors/${encodeURIComponent(id)}`,
  })
}

export function fetchCreateIntelMonitor(data: Api.Intel.MonitorRequest) {
  return request<Api.Intel.Monitor>({
    url: '/intel/monitors',
    method: 'post',
    data,
  })
}

export function fetchUpdateIntelMonitor(
  id: string,
  data: Api.Intel.MonitorRequest
) {
  return request<Api.Intel.Monitor>({
    url: `/intel/monitors/${encodeURIComponent(id)}`,
    method: 'put',
    data,
  })
}

export function fetchDeleteIntelMonitor(id: string) {
  return request<null>({
    url: `/intel/monitors/${encodeURIComponent(id)}`,
    method: 'delete',
  })
}

export function fetchSetIntelMonitorEnabled(id: string, enabled: boolean) {
  return request<Api.Intel.Monitor>({
    url: `/intel/monitors/${encodeURIComponent(id)}/enable`,
    method: 'post',
    data: { enabled },
  })
}

export function fetchRunIntelMonitor(id: string) {
  return request<Api.Intel.MonitorRun>({
    url: `/intel/monitors/${encodeURIComponent(id)}/run`,
    method: 'post',
  })
}

export function fetchIntelMonitorResults(id: string) {
  return request<Api.Intel.MonitorView>({
    url: `/intel/monitors/${encodeURIComponent(id)}/results`,
  })
}

/** Console-managed GitHub/CVE credentials. */
export function fetchGetEnrichment() {
  return request<Api.Enrich.EnrichmentStatus>({ url: '/settings/enrich' })
}

export function fetchUpdateEnrichment(data: Api.Enrich.EnrichmentConfig) {
  return request<Api.Enrich.EnrichmentStatus>({
    url: '/settings/enrich',
    method: 'put',
    data,
  })
}
