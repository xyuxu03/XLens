import { getAuthorization, request, xlensBaseURL, authFetch } from '../request';

async function ruleFileRequest(path: string, init?: RequestInit): Promise<Blob> {
  const headers = new Headers(init?.headers);
  headers.set('Authorization', getAuthorization() ?? '');
  const res = await authFetch(`${xlensBaseURL}${path}`, { ...init, headers });
  if (!res.ok) {
    const text = await res.text();
    let message = text;
    try {
      message = JSON.parse(text)?.error || text;
    } catch {
      // The endpoint may return a plain-text proxy error.
    }
    throw new Error(message || `请求失败：HTTP ${res.status}`);
  }
  return res.blob();
}

function queryPath(path: string, params: Record<string, string>) {
  return `${path}?${new URLSearchParams(params).toString()}`;
}

/** Nuclei 模板检索；scope=custom 时包含 disabled 文件。 */
export function fetchNucleiTemplates(params?: Api.Rules.TemplateQuery) {
  return request<Api.Rules.TemplatePage>({ url: '/rules/nuclei/templates', params });
}

export function fetchNucleiTemplateSource(path: string) {
  return request<Api.Rules.TemplateSource>({ url: '/rules/nuclei/template', params: { path } });
}

export function fetchCreateNucleiTemplate(data: Api.Rules.TemplateWriteRequest) {
  return request<Api.Rules.Template>({ url: '/rules/nuclei/templates', method: 'post', data });
}

export function fetchUpdateNucleiTemplate(data: Api.Rules.TemplateWriteRequest) {
  return request<{ path: string; id: string; name: string; saved: boolean }>({
    url: '/rules/nuclei/template',
    method: 'put',
    data
  });
}

export function fetchDeleteNucleiTemplate(path: string) {
  return request<{ deleted: boolean }>({ url: '/rules/nuclei/template', method: 'delete', params: { path } });
}

export function fetchSetNucleiTemplateEnabled(path: string, enabled: boolean) {
  return request<{ path: string; enabled: boolean }>({
    url: '/rules/nuclei/template/toggle',
    method: 'post',
    data: { path, enabled }
  });
}

export function fetchDownloadNucleiTemplate(path: string) {
  return ruleFileRequest(queryPath('/rules/nuclei/template/download', { path }));
}

export function fetchExportNucleiTemplates(paths: string[]) {
  return ruleFileRequest('/rules/nuclei/templates/export', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ paths })
  });
}

/** 单模板、单目标创建 vulnerability_scan；路径仅用于服务端受控读取。 */
export function fetchDryRunNucleiTemplate(data: Api.Rules.DryRunRequest) {
  return request<Api.Rules.DryRunResult>({ url: '/rules/nuclei/dry-run', method: 'post', data });
}

/** 启动后台模板同步；不传 source_url 时后端按内置源列表自动回退。 */
export function fetchSyncNucleiTemplates(sourceUrl?: string) {
  return request<Api.Rules.SyncStatus>({
    url: '/rules/nuclei/sync',
    method: 'post',
    data: sourceUrl ? { source_url: sourceUrl } : undefined
  });
}

/** 查询后台同步状态；请求取消或页面切换不会取消后端下载。 */
export function fetchNucleiSyncStatus() {
  return request<Api.Rules.SyncStatus>({ url: '/rules/nuclei/sync' });
}

export function fetchNucleiStats() {
  return request<Api.Rules.Stats>({ url: '/rules/nuclei/stats' });
}

/** 上传模板包 / 单模板，multipart file。 */
export async function uploadNucleiTemplates(file: File): Promise<{ extracted: number; total: number }> {
  const form = new FormData();
  form.append('file', file);
  const res = await authFetch(`${xlensBaseURL}/rules/nuclei/upload`, {
    method: 'POST',
    headers: { Authorization: getAuthorization() ?? '' },
    body: form
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data?.error || `上传失败：HTTP ${res.status}`);
  return data;
}

export function fetchDictionaries() {
  return request<{ items: Api.Rules.Dictionary[] }>({ url: '/rules/dictionaries' });
}

export function fetchDictionaryPreview(params: {
  name: string;
  search?: string;
  offset?: number;
  limit?: number;
}) {
  return request<{ items: string[]; total: number; offset: number; limit: number; custom: boolean }>({
    url: '/rules/dictionaries/preview',
    params
  });
}

export function fetchDictionarySource(name: string) {
  return request<Api.Rules.DictionarySource>({ url: '/rules/dictionaries/content', params: { name } });
}

export function fetchSaveDictionary(name: string, content: string) {
  return request<{ name: string; saved: boolean; custom: boolean; count: number }>({
    url: '/rules/dictionaries',
    method: 'put',
    data: { name, content }
  });
}

export async function uploadDictionary(name: string, file: File) {
  const form = new FormData();
  form.append('name', name);
  form.append('file', file);
  const res = await authFetch(`${xlensBaseURL}/rules/dictionaries/upload`, {
    method: 'POST',
    headers: { Authorization: getAuthorization() ?? '' },
    body: form
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data?.error || `字典上传失败：HTTP ${res.status}`);
  return data as { name: string; uploaded: boolean; custom: boolean; count: number; size: number };
}

export function fetchExportDictionary(name: string) {
  return ruleFileRequest(queryPath('/rules/dictionaries/export', { name }));
}

/** 指纹库列表（内置语料 + 自建规则，服务端分页）。 */
export function fetchFingerprints(params?: { q?: string; limit?: number; offset?: number }) {
  return request<{ items: Api.Rules.Fingerprint[]; total: number }>({ url: '/rules/fingerprints', params });
}

export function fetchCreateFingerprint(data: Partial<Api.Rules.Fingerprint>) {
  return request<Api.Rules.Fingerprint>({ url: '/rules/fingerprints', method: 'post', data });
}

export function fetchUpdateFingerprint(id: string, data: Partial<Api.Rules.Fingerprint>) {
  return request<Api.Rules.Fingerprint>({ url: `/rules/fingerprints/${id}`, method: 'put', data });
}

export function fetchDeleteFingerprints(ids: string[]) {
  return request<{ deleted: number }>({ url: '/rules/fingerprints/delete', method: 'post', data: { ids } });
}

export function fetchImportFingerprints(rules: Partial<Api.Rules.Fingerprint>[]) {
  return request<{ imported: number; total: number }>({ url: '/rules/fingerprints/import', method: 'post', data: { rules } });
}

export function fetchExportFingerprints() {
  return request<{ rules: Api.Rules.Fingerprint[] }>({ url: '/rules/fingerprints/export' });
}

/** 误报抑制规则：原始观测保留，普通资产查询默认隐藏命中项。 */
export function fetchFalsePositiveBlacklist(params?: { search?: string; offset?: number; limit?: number }) {
  return request<{ items: Api.Rules.FalsePositive[]; total: number }>({ url: '/rules/false-positives', params });
}

export function fetchCreateFalsePositive(data: Api.Rules.FalsePositiveWriteRequest) {
  return request<Api.Rules.FalsePositive>({ url: '/rules/false-positives', method: 'post', data });
}

export function fetchUpdateFalsePositive(id: string, data: Api.Rules.FalsePositiveWriteRequest) {
  return request<Api.Rules.FalsePositive>({ url: `/rules/false-positives/${encodeURIComponent(id)}`, method: 'put', data });
}

export function fetchDeleteFalsePositive(id: string) {
  return request<{ deleted: boolean }>({ url: `/rules/false-positives/${encodeURIComponent(id)}`, method: 'delete' });
}
