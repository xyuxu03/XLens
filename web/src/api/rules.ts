import { authFetchBlob, authFetchJson } from './auth-fetch'
import { apiUrl } from './base-url'
import { request, type RequestOptions } from './http'

function queryPath(path: string, params: Record<string, string>) {
  return apiUrl(path, params)
}

/** Nuclei template search; scope=custom includes disabled files. */
export function fetchNucleiTemplates(
  params?: Api.Rules.TemplateQuery,
  options?: RequestOptions
) {
  return request<Api.Rules.TemplatePage>({
    url: '/rules/nuclei/templates',
    params,
    signal: options?.signal,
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
export function fetchNucleiSyncStatus(options?: RequestOptions) {
  return request<Api.Rules.SyncStatus>({
    url: '/rules/nuclei/sync',
    signal: options?.signal,
  })
}

export function fetchNucleiStats(options?: RequestOptions) {
  return request<Api.Rules.Stats>({
    url: '/rules/nuclei/stats',
    signal: options?.signal,
  })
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

/** 字典卡片列表：标题/描述/词条数均来自后端。 */
export function fetchDictionaries(options?: RequestOptions) {
  return request<{ items: Api.Rules.Dictionary[] }>({
    url: '/rules/dictionaries',
    signal: options?.signal,
  })
}

export function fetchDictionaryEntries(
  params: Api.Rules.DictionaryEntriesQuery,
  options?: RequestOptions
) {
  return request<Api.Rules.DictionaryEntriesPage>({
    url: '/rules/dictionaries/entries',
    params,
    signal: options?.signal,
  })
}

export function fetchAddDictionaryEntries(
  data: Api.Rules.DictionaryEntriesWriteRequest
) {
  return request<Api.Rules.DictionaryEntriesWriteResult>({
    url: '/rules/dictionaries/entries',
    method: 'post',
    data,
  })
}

export function fetchDeleteDictionaryEntries(name: string, ids: number[]) {
  return request<Api.Rules.DictionaryDeleteResult>({
    url: '/rules/dictionaries/entries',
    method: 'delete',
    params: { name, ids: ids.join(',') },
  })
}

/** 追加导入 TXT（逐行词条，≤4MB）；credential 字典需携带 kind。 */
export function importDictionary(
  name: string,
  file: File,
  kind?: Api.Rules.DictionaryEntryKind
) {
  const form = new FormData()
  form.append('name', name)
  if (kind) form.append('kind', kind)
  form.append('file', file)
  return authFetchJson<Api.Rules.DictionaryEntriesWriteResult>(
    apiUrl('/rules/dictionaries/import'),
    { method: 'POST', body: form }
  )
}

/** 导出字典原文；credential 字典 kind 必传。 */
export function fetchExportDictionary(
  name: string,
  kind?: Api.Rules.DictionaryEntryKind
) {
  return authFetchBlob(apiUrl('/rules/dictionaries/export', { name, kind }))
}

/** 丢弃自定义修改，恢复为内置默认词条。 */
export function fetchResetDictionary(name: string) {
  return request<Api.Rules.DictionaryResetResult>({
    url: '/rules/dictionaries/reset',
    method: 'post',
    data: { name },
  })
}

/** Fingerprint library (built-in corpus + custom rules), server paged. */
export function fetchFingerprints(
  params?: {
    q?: string
    limit?: number
    offset?: number
  },
  options?: RequestOptions
) {
  return request<{ items: Api.Rules.Fingerprint[]; total: number }>({
    url: '/rules/fingerprints',
    params,
    signal: options?.signal,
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
export function fetchCreateFalsePositive(
  data: Api.Rules.FalsePositiveWriteRequest
) {
  return request<Api.Rules.FalsePositive>({
    url: '/rules/false-positives',
    method: 'post',
    data,
  })
}
