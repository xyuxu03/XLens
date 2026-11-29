import { authFetchBlob, authFetchJson } from './auth-fetch'
import { apiUrl } from './base-url'
import { request } from './http'

function queryPath(path: string, params: Record<string, string>) {
  return apiUrl(path, params)
}

/** Nuclei template search; scope=custom includes disabled files. */
export function fetchNucleiTemplates(params?: Api.Rules.TemplateQuery) {
  return request<Api.Rules.TemplatePage>({
    url: '/rules/nuclei/templates',
    params,
  })
}

export function fetchNucleiTemplateSource(path: string) {
  return request<Api.Rules.TemplateSource>({
    url: '/rules/nuclei/template',
    params: { path },
  })
}

export function fetchCreateNucleiTemplate(
  data: Api.Rules.TemplateWriteRequest
) {
  return request<Api.Rules.Template>({
    url: '/rules/nuclei/templates',
    method: 'post',
    data,
  })
}

export function fetchUpdateNucleiTemplate(
  data: Api.Rules.TemplateWriteRequest
) {
  return request<{ path: string; id: string; name: string; saved: boolean }>({
    url: '/rules/nuclei/template',
    method: 'put',
    data,
  })
}

export function fetchDeleteNucleiTemplate(path: string) {
  return request<{ deleted: boolean }>({
    url: '/rules/nuclei/template',
    method: 'delete',
    params: { path },
  })
}

export function fetchSetNucleiTemplateEnabled(path: string, enabled: boolean) {
  return request<{ path: string; enabled: boolean }>({
    url: '/rules/nuclei/template/toggle',
    method: 'post',
    data: { path, enabled },
  })
}

export function fetchDownloadNucleiTemplate(path: string) {
  return authFetchBlob(queryPath('/rules/nuclei/template/download', { path }))
}

export function fetchExportNucleiTemplates(paths: string[]) {
  return authFetchBlob(apiUrl('/rules/nuclei/templates/export'), {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ paths }),
  })
}

/** Create one vulnerability_scan from a single template/target dry run. */
export function fetchDryRunNucleiTemplate(data: Api.Rules.DryRunRequest) {
  return request<Api.Rules.DryRunResult>({
    url: '/rules/nuclei/dry-run',
    method: 'post',
    data,
  })
}

/** Start a background template sync; no source_url uses the built-in mirrors. */
export function fetchSyncNucleiTemplates(sourceUrl?: string) {
  return request<Api.Rules.SyncStatus>({
    url: '/rules/nuclei/sync',
    method: 'post',
    data: sourceUrl ? { source_url: sourceUrl } : undefined,
  })
}

/** Background sync state; leaving the page does not cancel the download. */
export function fetchNucleiSyncStatus() {
  return request<Api.Rules.SyncStatus>({ url: '/rules/nuclei/sync' })
}

export function fetchNucleiStats() {
  return request<Api.Rules.Stats>({ url: '/rules/nuclei/stats' })
}

/** Upload a template archive or single template as multipart `file`. */
export function uploadNucleiTemplates(file: File) {
  const form = new FormData()
  form.append('file', file)
  return authFetchJson<{ extracted: number; total: number }>(
    apiUrl('/rules/nuclei/upload'),
    { method: 'POST', body: form }
  )
}

export function fetchDictionaries() {
  return request<{ items: Api.Rules.Dictionary[] }>({
    url: '/rules/dictionaries',
  })
}

export function fetchDictionaryPreview(params: {
  name: string
  search?: string
  offset?: number
  limit?: number
}) {
  return request<{
    items: string[]
    total: number
    offset: number
    limit: number
    custom: boolean
  }>({ url: '/rules/dictionaries/preview', params })
}

export function fetchDictionarySource(name: string) {
  return request<Api.Rules.DictionarySource>({
    url: '/rules/dictionaries/content',
    params: { name },
  })
}

export function fetchSaveDictionary(name: string, content: string) {
  return request<{
    name: string
    saved: boolean
    custom: boolean
    count: number
  }>({
    url: '/rules/dictionaries',
    method: 'put',
    data: { name, content },
  })
}

export function uploadDictionary(name: string, file: File) {
  const form = new FormData()
  form.append('name', name)
  form.append('file', file)
  return authFetchJson<{
    name: string
    uploaded: boolean
    custom: boolean
    count: number
    size: number
  }>(apiUrl('/rules/dictionaries/upload'), { method: 'POST', body: form })
}

export function fetchExportDictionary(name: string) {
  return authFetchBlob(queryPath('/rules/dictionaries/export', { name }))
}

/** Fingerprint library (built-in corpus + custom rules), server paged. */
export function fetchFingerprints(params?: {
  q?: string
  limit?: number
  offset?: number
}) {
  return request<{ items: Api.Rules.Fingerprint[]; total: number }>({
    url: '/rules/fingerprints',
    params,
  })
}

export function fetchCreateFingerprint(data: Partial<Api.Rules.Fingerprint>) {
  return request<Api.Rules.Fingerprint>({
    url: '/rules/fingerprints',
    method: 'post',
    data,
  })
}

export function fetchUpdateFingerprint(
  id: string,
  data: Partial<Api.Rules.Fingerprint>
) {
  return request<Api.Rules.Fingerprint>({
    url: `/rules/fingerprints/${encodeURIComponent(id)}`,
    method: 'put',
    data,
  })
}

export function fetchDeleteFingerprints(ids: string[]) {
  return request<{ deleted: number }>({
    url: '/rules/fingerprints/delete',
    method: 'post',
    data: { ids },
  })
}

export function fetchImportFingerprints(
  rules: Partial<Api.Rules.Fingerprint>[]
) {
  return request<{ imported: number; total: number }>({
    url: '/rules/fingerprints/import',
    method: 'post',
    data: { rules },
  })
}

export function fetchExportFingerprints() {
  return request<{ rules: Api.Rules.Fingerprint[] }>({
    url: '/rules/fingerprints/export',
  })
}

/** False-positive suppression: observations stay, normal asset queries hide them. */
export function fetchFalsePositiveBlacklist(params?: {
  search?: string
  offset?: number
  limit?: number
}) {
  return request<{ items: Api.Rules.FalsePositive[]; total: number }>({
    url: '/rules/false-positives',
    params,
  })
}

export function fetchCreateFalsePositive(
  data: Api.Rules.FalsePositiveWriteRequest
) {
  return request<Api.Rules.FalsePositive>({
    url: '/rules/false-positives',
    method: 'post',
    data,
  })
}

export function fetchUpdateFalsePositive(
  id: string,
  data: Api.Rules.FalsePositiveWriteRequest
) {
  return request<Api.Rules.FalsePositive>({
    url: `/rules/false-positives/${encodeURIComponent(id)}`,
    method: 'put',
    data,
  })
}

export function fetchDeleteFalsePositive(id: string) {
  return request<{ deleted: boolean }>({
    url: `/rules/false-positives/${encodeURIComponent(id)}`,
    method: 'delete',
  })
}
